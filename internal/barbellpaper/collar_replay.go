package barbellpaper

import (
	"slices"
	"time"

	"gelt/internal/money"
)

type collarBundle struct {
	Schema   string          `json:"schema"`
	Locked   bool            `json:"tier3_locked"`
	Sessions []collarSession `json:"sessions"`
}

type collarSession struct {
	Forward forward       `json:"forward"`
	Before  snapshot      `json:"before"`
	Book    collars       `json:"book"`
	Results []observation `json:"results"`
	After   snapshot      `json:"after"`
}

// CollarAudit measures only terminal synthetic outcomes. A missing sample
// has no price or completion statistic, even when its session was refused.
type CollarAudit struct {
	Schema           string             `json:"schema"`
	Sessions         int                `json:"sessions"`
	Fills            int                `json:"fills"`
	Wide             int                `json:"deferred_wide_spread"`
	Stale            int                `json:"refused_stale_quote"`
	MedianDrift      *money.WireDecimal `json:"median_price_drift_bps"`
	P95Drift         *money.WireDecimal `json:"p95_price_drift_bps"`
	MedianCompletion *money.WireDecimal `json:"median_exposure_completion_bps"`
	MaxUnfinished    string             `json:"max_unfinished_notional_usd"`
	LatchPreserved   bool               `json:"breaker_latched_preserved"`
	FloorIntact      bool               `json:"owner_btc_floor_intact"`
	Locked           bool               `json:"tier3_locked"`
}

type collarReplay struct {
	report            CollarAudit
	latched           bool
	seen              map[string]bool
	drift, completion []money.Decimal
	maxUnfinished     money.Decimal
}

// AuditCollarReplay has no transport, wall clock, journal or account reader.
func AuditCollarReplay(raw []byte) (CollarAudit, error) {
	var b collarBundle
	if len(raw) > 4<<20 || !canonical(raw, &b) || b.Schema != "gelt.synthetic.collar_replay.v1" ||
		!b.Locked || len(b.Sessions) < 2 || len(b.Sessions) > maxBars || OwnerBTCFloor != "0.000207247" {
		return CollarAudit{}, errInput
	}
	r := collarReplay{seen: map[string]bool{}}
	for i, s := range b.Sessions {
		if i > 0 {
			prev := b.Sessions[i-1]
			if !s.Forward.AsOf.After(prev.Forward.AsOf) || !s.Before.At.After(prev.After.At) ||
				s.Forward.Strategy != prev.Forward.Strategy {
				return CollarAudit{}, errInput
			}
			// Marks and equity may change between bars, cash and units may not.
			if _, err := (cycle{Before: prev.After}).checkBalances(s.Before); err != nil {
				return CollarAudit{}, errInput
			}
		}
		if err := r.step(s); err != nil {
			return CollarAudit{}, errInput
		}
	}
	r.report.Schema = "gelt.synthetic.collar_audit.v1"
	r.report.Sessions = len(b.Sessions)
	r.report.Fills = len(r.drift)
	r.report.MedianDrift = collarMedian(r.drift)
	if n := len(r.drift); n > 0 {
		p := wire(r.drift[(95*n-1)/100], 12)
		r.report.P95Drift = &p
	}
	r.report.MedianCompletion = collarMedian(r.completion)
	r.report.MaxUnfinished = dollars(r.maxUnfinished)
	r.report.Locked, r.report.FloorIntact, r.report.LatchPreserved = true, true, true
	return r.report, nil
}

// Sort the exact samples once, before either percentile is displayed.
func collarMedian(values []money.Decimal) *money.WireDecimal {
	n := len(values)
	if n == 0 {
		return nil
	}
	slices.SortFunc(values, money.Decimal.Cmp)
	m := values[n/2].Add(values[(n-1)/2]).Quo(money.Int(2))
	v := wire(m, 12)
	return &v
}

// Require explicit owner inventory, including on otherwise flat bars.
// holdings subtracts the protected floor, so check raw quantities first.
func replayAccount(s snapshot) (map[string]holding, error) {
	_, equityOK := balance(s.Equity)
	_, cashOK := cashBalance(s.Cash)
	if !equityOK || !cashOK || s.At.Location() != time.UTC || s.PendingBuys != nil ||
		s.PendingSource != nil || s.PendingPricing != nil || inventory(s)["BTC/USD"].Cmp(owner) < 0 {
		return nil, errInput
	}
	for _, p := range s.Positions {
		if p.Qty != p.Available {
			return nil, errInput
		}
	}
	return holdings(s.Positions)
}

// Isolate age from malformed or future quotes. Even an inactive stale row
// refuses the entire routine book, without vetoing priority exits.
func (s collarSession) staleBook(p Plan) (bool, error) {
	if s.Book.Floors != nil {
		return false, errInput
	}
	seen := map[string]bool{}
	stale := false
	for _, row := range s.Book.Quotes {
		at, err := time.Parse(time.RFC3339Nano, row.At)
		if err != nil || at.After(p.At) {
			return false, errInput
		}
		if _, ok := s.Book.market(row.Symbol, at); !ok {
			return false, errInput
		}
		seen[row.Symbol] = true
		stale = stale || p.At.Sub(at) > time.Duration(s.Book.MaxAgeMS)*time.Millisecond
	}
	routine := false
	for _, i := range p.Intents {
		if !i.Priority {
			routine = true
			if !seen[i.Symbol] {
				return false, errInput
			}
		}
	}
	return routine && stale, nil
}

func (r *collarReplay) step(s collarSession) error {
	before, err := replayAccount(s.Before)
	if err != nil || s.Results == nil || !s.After.At.After(s.Before.At) ||
		s.Before.At.Truncate(24*time.Hour) != s.Forward.AsOf {
		return errInput
	}
	after, err := replayAccount(s.After)
	if err != nil {
		return err
	}
	openingEquity, _ := balance(s.Before.Equity)
	mustFlatten := r.latched || openingEquity.Cmp(money.Int(425)) <= 0 || s.Forward.State == "breaker_halted"
	p, err := planAccount(s.Forward, s.Before, r.latched, &s.Book, nil)
	if err != nil || !p.Locked || p.Breaker != mustFlatten {
		return errInput
	}
	stale, err := s.staleBook(p)
	if err != nil {
		return err
	}
	if stale {
		r.report.Stale++
	}
	c := cycle{Receipt: s.Forward, Before: s.Before, Breaker: p.Breaker}
	for _, i := range p.Intents {
		empty := s.Forward.ETFHeld == ""
		if isCrypto(i.Symbol) {
			empty = s.Forward.CryptoHeld == ""
		}
		if i.Priority != (mustFlatten || empty) {
			return errInput
		}
		if i.Priority {
			if i.Deferred == "SPREAD_SPIKE_VETO" || i.Deferred == "STALE_OR_MISSING_QUOTE" ||
				i.Order != nil && (i.Order.Type != "market" || i.Order.Side != "sell") {
				return errInput
			}
		} else if stale {
			continue
		} else if i.Deferred == "SPREAD_SPIKE_VETO" {
			r.report.Wide++
		}
		if i.Order == nil {
			continue
		}
		if len(c.Orders) >= len(s.Results) {
			return errInput
		}
		a := &s.Results[len(c.Orders)]
		o := *i.Order
		if !o.validShape() || !i.Priority && o.Type != "limit" || !a.valid(o) || !a.terminal() || r.seen[o.ID] || r.seen[a.Broker] {
			return errInput
		}
		r.seen[o.ID], r.seen[a.Broker] = true, true
		c.Orders = append(c.Orders, tracked{Order: o, Last: a})
	}
	if len(c.Orders) != len(s.Results) {
		return errInput
	}
	if _, err := c.checkBalances(s.After); err != nil {
		return err
	}
	if len(c.Orders) > 0 {
		if err := r.measure(c, before); err != nil {
			return err
		}
	}
	// A closed exchange, an empty plan or a rebound cannot settle a latch.
	// A breach first seen in the closing snapshot requires a later cycle.
	equity, _ := balance(s.After.Equity)
	r.latched = p.Breaker
	if p.Breaker && len(c.Orders) > 0 {
		r.latched = false
		for _, h := range after {
			r.latched = r.latched || !h.units.IsZero()
		}
	}
	if !p.Breaker && equity.Cmp(money.Int(425)) <= 0 {
		r.latched = true
	}
	return nil
}

func (r *collarReplay) measure(c cycle, book map[string]holding) error {
	e, err := cycleExposure(c)
	if err != nil {
		return err
	}
	// Recompute the ratio from the lossless dollars, never from the
	// two-place completion field used by a single-cycle display.
	intended, err := money.Parse(e.IntendedNotionalUSD)
	if err != nil || intended.Sign() <= 0 {
		return errInput
	}
	filled, err := money.Parse(e.FilledNotionalUSD)
	if err != nil {
		return errInput
	}
	r.completion = append(r.completion, filled.Mul(money.Int(10000)).Quo(intended))
	if gap := intended.Sub(filled); gap.Cmp(r.maxUnfinished) > 0 {
		r.maxUnfinished = gap
	}
	for _, t := range c.Orders {
		qty, _ := decimal(t.Last.Qty)
		if qty.IsZero() {
			continue
		}
		ref := book[t.Order.Symbol].price
		if t.Order.LimitPrice != nil {
			ref, _ = decimal(t.Order.LimitPrice.String())
		}
		price, _ := decimal(t.Last.Price)
		r.drift = append(r.drift, price.Sub(ref).Abs().Mul(money.Int(10000)).Quo(ref))
	}
	return nil
}
