package barbellpaper

import (
	"slices"
	"strconv"
	"time"

	"gelt/internal/execsim"
	"gelt/internal/money"
)

// Pricing is optional. Nil inputs preserve the original market planner.
type Pricing struct {
	Quotes, Floors []byte
	// StrictQuotes checks a supplied CLI snapshot as one book. Historical
	// plans still reconstruct from their original per-symbol policy.
	StrictQuotes bool
}

// Save the opening policy alongside the decision, never reprice an existing
// claim using the next cycle's clock or a replacement quote.
type collars struct {
	MaxAgeMS int64        `json:"max_age_ms"`
	Quotes   []quote      `json:"quotes"`
	Floors   *floorReport `json:"floors,omitempty"`
}

type quote struct {
	Symbol  string `json:"symbol"`
	At      string `json:"ts_utc,omitempty"`
	Bid     string `json:"bid,omitempty"`
	Ask     string `json:"ask,omitempty"`
	BidSize string `json:"bid_size,omitempty"`
	AskSize string `json:"ask_size,omitempty"`
}

type floorReport struct {
	Schema string     `json:"schema"`
	Max    string     `json:"max_floor_bps"`
	Floors []floorRow `json:"floors"`
}

type floorRow struct {
	Symbol  string `json:"symbol"`
	Matched int    `json:"matched"`
	Median  string `json:"median_abs_drift_bps,omitempty"`
	Current string `json:"current_floor_bps"`
	New     string `json:"new_floor_bps"`
	Action  string `json:"action"`
}

// Check the full FLEET-795 recommendation, including inactive symbols.
// The raw drift evidence is not part of this receipt.
func (r floorRow) valid(base int) bool {
	current, err := strconv.Atoi(r.Current)
	if err != nil || strconv.Itoa(current) != r.Current || current < base || current > 200 || r.Matched < 0 {
		return false
	}
	var median money.Decimal
	if r.Matched != 0 {
		var ok bool
		median, ok = amount(r.Median, 13)
		if !ok {
			return false
		}
	} else if r.Median != "" {
		return false
	}
	next, action := current, "HOLD_INSUFFICIENT_SAMPLES"
	if r.Matched >= 15 {
		action = "HOLD_WITHIN_THRESHOLD"
		if median.Cmp(money.Int(10)) > 0 {
			action = "RAISED_FLOOR"
			for next < 200 && money.Int(int64(next-current)).Cmp(median) < 0 {
				next++
			}
			if next == 200 {
				action = "CAPPED_HALT_RECOMMENDED"
			}
		}
	}
	return r.New == strconv.Itoa(next) && r.Action == action
}

func (c *collars) valid() bool {
	if c == nil {
		return true
	}
	if c.MaxAgeMS <= 0 || c.MaxAgeMS > 60000 || c.Quotes == nil || len(c.Quotes) > 7 {
		return false
	}
	seen := map[string]bool{}
	for _, q := range c.Quotes {
		if seen[q.Symbol] || !isCrypto(q.Symbol) && !isETF(q.Symbol) {
			return false
		}
		seen[q.Symbol] = true
	}
	if f := c.Floors; f != nil {
		symbols := [...]string{"BTC/USD", "ETH/USD", "SOL/USD", "AVAX/USD", "LTC/USD", "LINK/USD"}
		if f.Schema != "gelt.execsim.spread_floors.v1" || f.Max != "200" || len(f.Floors) != len(symbols) {
			return false
		}
		for j, row := range f.Floors {
			base := 35
			if isCrypto(row.Symbol) {
				base = 20
			}
			if row.Symbol != symbols[j] || !row.valid(base) {
				return false
			}
		}
	}
	return true
}

func (p Pricing) parse() (*collars, error) {
	if p.Quotes == nil && p.Floors == nil {
		return nil, nil
	}
	var c collars
	if !canonical(p.Quotes, &c) || c.Floors != nil {
		return nil, errInput
	}
	if p.Floors != nil {
		c.Floors = &floorReport{}
		if !canonical(p.Floors, c.Floors) {
			return nil, errInput
		}
	}
	if !c.valid() {
		return nil, errInput
	}
	return &c, nil
}

func (c *collars) market(symbol string, now time.Time) (execsim.Quote, bool) {
	for _, row := range c.Quotes {
		if row.Symbol != symbol {
			continue
		}
		at, err := time.Parse(time.RFC3339Nano, row.At)
		if err != nil || at.IsZero() || at.Location() != time.UTC || at.Format(time.RFC3339Nano) != row.At ||
			at.After(now) || now.Sub(at) > time.Duration(c.MaxAgeMS)*time.Millisecond {
			break
		}
		q := execsim.Quote{Symbol: symbol, Time: at, Source: "offline"}
		for _, field := range []struct {
			text string
			dest *money.Decimal
		}{{row.Bid, &q.Bid}, {row.Ask, &q.Ask}, {row.BidSize, &q.BidSize}, {row.AskSize, &q.AskSize}} {
			value, ok := decimal(field.text)
			if !ok || value.Sign() <= 0 || value.Cmp(money.Int(1_000_000_000_000)) >= 0 {
				return execsim.Quote{}, false
			}
			exact, _ := money.Parse(value.Fixed(9))
			if value != exact {
				return execsim.Quote{}, false
			}
			*field.dest = value
		}
		return q, q.Bid.Cmp(q.Ask) < 0
	}
	return execsim.Quote{}, false
}

// Check every supplied row, even one not selected by the planner. A bad
// second sleeve must not leave a routine order eligible in the first.
// Priority market exits do not depend on quotes or reserve any new cash.
func (pricing Pricing) checkBook(c *collars, p Plan) error {
	if !pricing.StrictQuotes || p.Breaker {
		return nil
	}
	if len(p.Intents) > 0 && !slices.ContainsFunc(p.Intents, func(i Intent) bool { return !i.Priority }) {
		return nil
	}
	if c == nil || len(c.Quotes) == 0 {
		return errInput
	}
	fresh := make(map[string]bool, len(c.Quotes))
	for _, row := range c.Quotes {
		if _, ok := c.market(row.Symbol, p.At); !ok {
			return errInput
		}
		fresh[row.Symbol] = true
	}
	for _, intent := range p.Intents {
		if !intent.Priority && !fresh[intent.Symbol] {
			return errInput
		}
	}
	return nil
}

func (c *collars) apply(o *Order, at time.Time, emergency bool) string {
	q, valid := c.market(o.Symbol, at)
	d := execsim.Decision{Strategy: "barbell", Symbol: o.Symbol, Side: o.Side}
	if o.Qty != nil {
		d.Qty, _ = decimal(o.Qty.String())
	}
	if emergency {
		// Missing quotes cannot supply an execution estimate. The original
		// market exit still stands, with no manufactured price or fill.
		r, err := execsim.EvaluateCollar(q, d, execsim.CollarPolicy{EmergencyFlatten: true})
		if valid && err == nil && r.Reason == "EMERGENCY_IMMEDIATE" {
			qty := wire(r.FillQty, 9)
			o.Qty = &qty
		}
		return ""
	}
	const missing = "STALE_OR_MISSING_QUOTE"
	if !valid {
		return missing
	}
	maxBPS := money.Int(20)
	if c.Floors != nil {
		for _, row := range c.Floors.Floors {
			if row.Symbol == o.Symbol {
				maxBPS, _ = money.Parse(row.New)
			}
		}
	}
	if o.Side == "buy" {
		budget, _ := decimal(o.Notional.String())
		d.Qty = floor(budget.Quo(q.Ask), 9)
		if d.Qty.IsZero() {
			return "PRECISION"
		}
	}
	// The maximum permitted offset reaches the opposite touch for every
	// accepted spread. Never extrapolate past the touch or assume a fill.
	policy := execsim.CollarPolicy{MaxSpreadBPS: maxBPS, CollarOffsetBPS: maxBPS}
	r, err := execsim.EvaluateCollar(q, d, policy)
	if err != nil {
		return missing
	}
	if r.Action == "VETO_WIDE_SPREAD" || maxBPS == money.Int(200) {
		return "SPREAD_SPIKE_VETO"
	}
	if r.Reason != "MARKETABLE_LIMIT" {
		return missing
	}
	if isCrypto(o.Symbol) && d.Qty.Mul(r.FillPrice).Cmp(money.Int(10)) < 0 {
		return "CRYPTO_MINIMUM"
	}
	qty, limit := wire(d.Qty, 9), wire(r.FillPrice, 9)
	o.Type, o.Qty, o.LimitPrice, o.Notional = "limit", &qty, &limit, nil
	return ""
}

func (o Order) validShape() bool {
	if o.Type == "market" {
		return o.LimitPrice == nil && (o.Side == "buy" && o.Notional != nil && o.Qty == nil ||
			o.Side == "sell" && o.Qty != nil && o.Notional == nil)
	}
	if o.Type != "limit" || o.LimitPrice == nil || o.Qty == nil || o.Notional != nil {
		return false
	}
	qty, ok := amount(o.Qty.String(), 9)
	price, priced := amount(o.LimitPrice.String(), 9)
	return ok && priced && qty.Sign() > 0 && price.Sign() > 0 && (o.Side == "buy" || o.Side == "sell") &&
		(isCrypto(o.Symbol) && o.TIF == "gtc" || isETF(o.Symbol) && o.TIF == "day")
}

// A favorable previous partial fill cannot hide a later fill outside the limit.
func incrementWithinLimit(o Order, prev, next observation) bool {
	oldQty, _ := decimal(prev.Qty)
	qty, _ := decimal(next.Qty)
	oldPrice, _ := decimal(prev.Price)
	price, _ := decimal(next.Price)
	limit, _ := decimal(o.LimitPrice.String())
	value := qty.Mul(price).Sub(oldQty.Mul(oldPrice))
	delta := qty.Sub(oldQty)
	if delta.IsZero() {
		return value.IsZero()
	}
	cmp := value.Cmp(delta.Mul(limit))
	return delta.Sign() > 0 && value.Sign() > 0 && (o.Side == "buy" && cmp <= 0 || o.Side == "sell" && cmp >= 0)
}
