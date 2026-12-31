//go:build legacy_batches

package barbell500

import (
	"math/big"
	"slices"

	"gelt/internal/money"
)

type OverlayReport struct {
	Schema    string              `json:"schema"`
	Status    string              `json:"status"`
	Route     string              `json:"route"`
	Locked    bool                `json:"tier3_locked"`
	Synthetic bool                `json:"synthetic"`
	Holdout   bool                `json:"holdout_materialized"`
	Width     int                 `json:"batch_width"`
	Tapes     map[string]string   `json:"tape_sha256"`
	Rules     []overlayAllocation `json:"allocations"`
	Rows      []overlayRow        `json:"rows"`
}

type overlayRow struct {
	Window   string                        `json:"window"`
	Venue    string                        `json:"venue"`
	Stress   int64                         `json:"stress"`
	Bars     int                           `json:"observations"`
	ID       string                        `json:"id"`
	Sides    [5]int                        `json:"sides"`
	Deferred [5]int                        `json:"deferred_floor"`
	Trips    int                           `json:"breaker_trips"`
	Hard     int                           `json:"hard_trips"`
	Peak     int                           `json:"peak_trips"`
	Metrics  map[string]*money.WireDecimal `json:"metrics"`
	Delta    map[string]*money.WireDecimal `json:"delta_vs_lead_100"`
	Exact    map[string][2]string          `json:"exact"`
}

type overlayValues map[string]money.Decimal

func (a *overlayAccount) result(row *overlayRow, days int64) (overlayValues, error) {
	var fees money.Decimal
	for j, b := range a.books() {
		if b.held != "" || !b.units.IsZero() || b.cash != b.mark {
			return nil, errInvalid
		}
		fees = fees.Add(b.fees)
		row.Sides[j] = b.sides
	}
	if a.audit.Halted {
		row.Trips = 1
	}
	row.Hard, row.Peak = len(a.audit.Hard), len(a.audit.Peak)
	row.Deferred = a.deferred
	if !a.cashSum.Valid() || !a.equitySum.Valid() || a.equitySum.Sign() <= 0 {
		return nil, errInvalid
	}
	v := overlayValues{
		"final_usd": a.audit.Final, "fees_usd": fees,
		"net_pct":    a.audit.Final.Sub(money.Int(500)).Quo(money.Int(5)),
		"max_dd_pct": a.audit.MaxDD.Mul(money.Int(100)),
		"idle_pct":   a.cashSum.Mul(money.Int(100)).Quo(a.equitySum),
	}
	if calmar, ok := overlayCalmar(a.audit.Final, a.audit.MaxDD, days); ok {
		v["calmar"] = calmar
	}
	return v, nil
}

func (r *overlayRow) display(v, base overlayValues) error {
	r.Metrics = map[string]*money.WireDecimal{"calmar": nil}
	r.Delta = map[string]*money.WireDecimal{"calmar": nil}
	r.Exact = map[string][2]string{}
	for key, x := range v {
		w, err := money.NewWireDecimal(x, 12)
		if err != nil {
			return err
		}
		r.Metrics[key] = &w
		if key != "calmar" {
			q, ok := new(big.Rat).SetString(x.String())
			if !ok {
				return errInvalid
			}
			r.Exact[key] = [2]string{q.Num().String(), q.Denom().String()}
		}
		if y, ok := base[key]; ok {
			delta, err := money.NewWireDecimal(x.Sub(y), 12)
			if err != nil {
				return err
			}
			r.Delta[key] = &delta
		}
	}
	return nil
}

func (r *OverlayReport) compare(m overlayMarket, venue string, stress int64) error {
	window, days := "trainval", int64(len(m.dates))
	if m.first >= 0 {
		window, days = "bear_2022", 365
	}
	var base overlayValues
	for _, rule := range overlayAllocations {
		a := newOverlay(m, rule, stress)
		for n := range m.dates {
			if err := a.advance(m, n); err != nil {
				return err
			}
		}
		row := overlayRow{Window: window, Venue: venue, Stress: stress, ID: rule.ID, Bars: len(m.dates)}
		values, err := a.result(&row, days)
		if err != nil {
			return err
		}
		if base == nil {
			base = values
		}
		if err = row.display(values, base); err != nil {
			return err
		}
		r.Rows = append(r.Rows, row)
	}
	return nil
}

// CombinedOverlay accepts only Batch 37's authenticated inputs and
// wholly synthetic equivalents. No caller-supplied weights or horizons.
func CombinedOverlay(path, etf, cb, ap string) (OverlayReport, error) {
	s, d, pins, synthetic, err := crisisInputs(path, etf, cb, ap)
	if err != nil {
		return OverlayReport{}, err
	}
	first, _ := slices.BinarySearch(s.sessions, int64(bearStart))
	until, _ := slices.BinarySearch(s.sessions, int64(bearEnd))
	if first < 200 || until <= first+1 {
		return OverlayReport{}, errInvalid
	}
	r := OverlayReport{Schema: "gelt.batch38.combined-overlay.v1", Status: "NOT_QUALIFIED", Route: Route, Locked: true, Synthetic: synthetic,
		Width: len(overlayAllocations), Rules: slices.Clone(overlayAllocations[:]), Tapes: pins}
	plan := planDefense(s.e, s.sessions, cappedCore)
	m := overlayMarket{e: s.e, d: d, first: first, dates: s.sessions[first:until], policy: pathPolicy{defense: &plan, window: 20}}
	for stress := int64(1); stress <= 3; stress++ {
		if err := r.compare(m, "etf_only", stress); err != nil {
			return OverlayReport{}, err
		}
	}
	m.first = -1
	m.dates = make([]int64, (end-start)/day)
	for i := range m.dates {
		m.dates[i] = start + int64(i)*day
	}
	for _, venue := range []string{"coinbase", "alpaca"} {
		m.c = s.venues[venue]
		m.idle = washoutFlat(m.c)
		m.policy.gate = btcSignedGate(m.c.rows["BTC/USD"])
		for stress := int64(1); stress <= 3; stress++ {
			if err := r.compare(m, venue, stress); err != nil {
				return OverlayReport{}, err
			}
		}
	}
	return r, nil
}
