//go:build legacy_batches

package barbell500

import (
	"slices"

	"gelt/internal/money"
)

// The count is in ETF decisions from completed closes, never calendar days.
// Zero disables parking. Each window starts without a pending signal.
var shyRules = [...]struct {
	id      string
	confirm int
}{
	{"idle_cash_0pct", 0},
	{"shy_on_veto_immediate", 1},
	{"shy_on_veto_confirm_3d", 3},
	{"shy_on_veto_confirm_5d", 5},
}

type ShyCarryReport struct {
	Schema    string            `json:"schema"`
	Status    string            `json:"status"`
	Route     string            `json:"route"`
	Locked    bool              `json:"tier3_locked"`
	Holdout   bool              `json:"holdout_materialized"`
	Synthetic bool              `json:"synthetic"`
	Width     int               `json:"batch_width"`
	Tapes     map[string]string `json:"tape_sha256"`
	Rows      []shyRow          `json:"rows"`
}

type shyRow struct {
	Window     string                        `json:"window"`
	Venue      string                        `json:"venue"`
	Stress     int64                         `json:"stress"`
	ID         string                        `json:"id"`
	Bars       int                           `json:"observations"`
	RoundTrips int                           `json:"shy_round_trips"`
	Trips      int                           `json:"breaker_trips"`
	Metrics    map[string]*money.WireDecimal `json:"metrics"`
	Delta      map[string]*money.WireDecimal `json:"delta_vs_idle_cash_0pct"`
	Exact      map[string][2]string          `json:"exact"`
	NetDelta   string                        `json:"exact_net_delta_pp"`
}

type shyAccount struct {
	books                    invBooks
	ctrl                     manifestControl
	audit                    audit
	streak, trips            int
	fees, cashSum, equitySum money.Decimal
}

func newShyAccount(m overlayMarket, stress int64) *shyAccount {
	return &shyAccount{
		books: invPair(m.e, m.c, stress),
		ctrl:  manifestControl{books: invPair(m.e, m.c, stress), limits: invLimits{capUSD, capUSD}},
		audit: audit{high: money.Int(500)},
	}
}

// One ETF book allows switches at the same open without overlapping
// positions. Attribute only the change in SHY units at that open, including
// any partial resize. The other side of a switch is a core fee.
func (a *shyAccount) trade(index [2]int, targets [2]string, resize bool) error {
	j, b := index[0], a.books[0]
	before := b.fees
	var old, next money.Decimal
	if b.held == "SHY" {
		old = b.units
	}
	if a.ctrl.limits[0].Cmp(capUSD) > 0 {
		return errInvalid
	}
	if err := a.books.execute(index, targets, a.ctrl.limits, resize); err != nil {
		return err
	}
	if j < 0 {
		return nil
	}
	if b.held == "SHY" {
		next = b.units
	}
	if old == next {
		return nil
	}
	if next.IsZero() {
		a.trips++
	}
	gross := next.Sub(old).Abs().Mul(b.rows["SHY"][j].open)
	fee := gross.Mul(b.buy) // ETF entry and exit have the same rate.
	if fee.Cmp(b.fees.Sub(before)) > 0 || next.Cmp(old) > 0 && gross.Cmp(b.floor) < 0 {
		return errInvalid
	}
	a.fees = a.fees.Add(fee)
	return nil
}

func (a *shyAccount) breached(value money.Decimal) bool {
	return value.Cmp(money.Int(425)) <= 0 || value.Cmp(a.audit.high.Mul(money.MustParse("0.85"))) <= 0
}

// Never open or extend a parking position through a breaker. Preview
// the exact post-fee marks on copied sleeves, including crypto costs.
// If the fill would trip, latch and liquidate instead at this open.
func (a *shyAccount) parkUnsafe(index [2]int, targets [2]string, resize bool) (bool, error) {
	left, right := *a.books[0], *a.books[1]
	preview := invBooks{&left, &right}
	if err := preview.execute(index, targets, a.ctrl.limits, resize); err != nil {
		return false, err
	}
	return a.breached(preview.equity(index)), nil
}

func (a *shyAccount) advance(m overlayMarket, n, confirm int) error {
	ts := m.dates[n]
	if ts >= end || ts%day != 0 || n > 0 && ts <= m.dates[n-1] {
		return errCutoff
	}
	j, session := m.e.index[ts]
	i := -1
	if m.first >= 0 {
		j = m.first + n
	} else {
		if !session {
			j = -1
		}
		var ok bool
		if i, ok = m.c.index[ts]; !ok || i != n {
			return errInvalid
		}
	}
	index := [2]int{j, i}
	before := a.books.equity(index)
	// In every carry arm an opening breach preempts holds and switches,
	// regardless of the current ticker. Keep the frozen idle comparator's
	// post-cost latch. Closed ETF sessions still wait for reopening.
	if confirm > 0 && a.breached(before) {
		a.audit.Halted = true
	}
	var targets [2]string
	var resize bool
	if !a.audit.Halted && n < len(m.dates)-1 {
		if j >= 0 {
			targets[0] = m.policy.defense.symbols[j]
		}
		if i >= 0 {
			targets[1] = m.policy.choose(m.c, i, a.books[1].held)
			high := a.audit.Final == a.audit.high && before.Cmp(a.audit.high) >= 0
			// Keep the equal-budget sizing control entirely core-only.
			var err error
			resize, err = a.ctrl.step(index, targets[0], high, m.policy)
			if err != nil {
				return err
			}
		}
		if j >= 0 {
			if targets[0] != "" {
				a.streak = 0
			} else {
				a.streak++
				if confirm > 0 && a.streak >= confirm {
					targets[0] = "SHY"
				}
			}
		}
	}
	if targets[0] == "SHY" {
		unsafe, err := a.parkUnsafe(index, targets, resize)
		if err != nil {
			return err
		}
		if unsafe {
			a.audit.Halted = true
			targets, resize = [2]string{}, false
		}
	}
	if err := a.trade(index, targets, resize); err != nil {
		return err
	}
	value := a.books.equity(index)
	if err := a.audit.record(ts, value); err != nil {
		return err
	}
	a.audit.Halted = a.audit.Halted || a.audit.hard || a.audit.peak
	a.cashSum = a.cashSum.Add(money.Int(50)).Add(a.books[0].cash).Add(a.books[1].cash)
	a.equitySum = a.equitySum.Add(value)
	return nil
}

func (a *shyAccount) metrics(days int64) (overlayValues, error) {
	for _, b := range a.books {
		if b.held != "" || !b.units.IsZero() || b.cash != b.mark {
			return nil, errInvalid
		}
	}
	if !a.cashSum.Valid() || !a.equitySum.Valid() || a.equitySum.Sign() <= 0 {
		return nil, errInvalid
	}
	v := overlayValues{
		"final_usd": a.audit.Final, "fees_usd": a.books[0].fees.Add(a.books[1].fees),
		"shy_fees_usd": a.fees,
		"net_pct":      a.audit.Final.Sub(money.Int(500)).Quo(money.Int(5)),
		"max_dd_pct":   a.audit.MaxDD.Mul(money.Int(100)),
		"idle_pct":     a.cashSum.Mul(money.Int(100)).Quo(a.equitySum),
	}
	if c, ok := overlayCalmar(a.audit.Final, a.audit.MaxDD, days); ok {
		v["calmar"] = c
	}
	return v, nil
}

func (r *ShyCarryReport) compare(m overlayMarket, venue string) error {
	window, days := "trainval", int64(len(m.dates))
	if m.first >= 0 {
		window, days = "bear_2022", 365
	}
	for tier := int64(1); tier <= 3; tier++ {
		var base overlayValues
		for _, rule := range shyRules {
			a := newShyAccount(m, tier)
			for n := range m.dates {
				if err := a.advance(m, n, rule.confirm); err != nil {
					return err
				}
			}
			v, err := a.metrics(days)
			if err != nil {
				return err
			}
			if base == nil {
				base = v
			}
			var display overlayRow
			if err := display.display(v, base); err != nil {
				return err
			}
			row := shyRow{Window: window, Venue: venue, Stress: tier, ID: rule.id, Bars: len(m.dates), RoundTrips: a.trips,
				Metrics: display.Metrics, Delta: display.Delta, Exact: display.Exact, NetDelta: v["net_pct"].Sub(base["net_pct"]).String()}
			if a.audit.Halted {
				row.Trips = 1
			}
			r.Rows = append(r.Rows, row)
		}
	}
	return nil
}

// ShyCarryScreen accepts Batch 37's pinned, physically isolated inputs or
// wholly synthetic fixtures. Align adjusted SHY by date only after ranking
// the original universe. No additional distribution credit or yield model.
func ShyCarryScreen(path, etf, cb, ap string) (ShyCarryReport, error) {
	s, d, pins, synthetic, err := crisisInputs(path, etf, cb, ap)
	if err != nil {
		return ShyCarryReport{}, err
	}
	first, _ := slices.BinarySearch(s.sessions, int64(bearStart))
	until, _ := slices.BinarySearch(s.sessions, int64(bearEnd))
	if first < 200 || until <= first+1 {
		return ShyCarryReport{}, errInvalid
	}
	plan := planDefense(s.e, s.sessions, cappedCore)
	shy := make([]bar, len(s.sessions))
	for j, ts := range s.sessions {
		if ts >= end {
			return ShyCarryReport{}, errCutoff
		}
		if ts >= bearStart && ts < bearEnd || ts >= start {
			k, ok := d.index[ts]
			if !ok {
				return ShyCarryReport{}, errInvalid
			}
			shy[j] = d.rows["SHY"][k]
		}
	}
	s.e.rows["SHY"] = shy
	r := ShyCarryReport{Schema: "gelt.batch40.shy-carry.v1", Status: "NOT_QUALIFIED", Route: Route, Locked: true,
		Synthetic: synthetic, Width: len(shyRules), Tapes: pins}
	m := overlayMarket{e: s.e, first: first, dates: s.sessions[first:until], policy: pathPolicy{defense: &plan, window: 20}}
	if err := r.compare(m, "etf_only"); err != nil {
		return ShyCarryReport{}, err
	}
	m.first = -1
	m.dates = make([]int64, (end-start)/day)
	for i := range m.dates {
		m.dates[i] = start + int64(i)*day
	}
	for _, venue := range []string{"coinbase", "alpaca"} {
		m.c = s.venues[venue]
		m.policy.gate = btcSignedGate(m.c.rows["BTC/USD"])
		if err := r.compare(m, venue); err != nil {
			return ShyCarryReport{}, err
		}
	}
	return r, nil
}
