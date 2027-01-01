package barbell500

import (
	"slices"
	"time"

	"gelt/internal/money"
)

// Daily growth factors are (1 + APY)^(1/365), nearest at 40 places.
// The calendar index keeps a full year of constant principal at the
// advertised effective rate without treating the rate as nominal APR.
var sweepTerms = [...]struct{ id, pct, factor string }{
	{"idle_cash_0pct", "0", "1"},
	{"sweep_2pct", "2", "1.0000542552451767719379729880398919100685"},
	{"sweep_3_5pct", "3.5", "1.0000942549258735005246339281791755264156"},
	{"sweep_4_25pct", "4.25", "1.0001140384873482921651355585813963710823"},
}

type sweepYear [365]money.Decimal

func sweepRates(factor string) (sweepYear, error) {
	var rates sweepYear
	growth, err := money.Parse(factor)
	if err != nil {
		return rates, err
	}
	index, previous := one, one
	for i := range rates {
		index, err = money.Parse(index.Mul(growth).Fixed(40))
		if err != nil {
			return rates, err
		}
		mark, err := money.Parse(index.Fixed(30))
		if err != nil {
			return rates, err
		}
		rates[i] = mark.Sub(previous).Quo(previous)
		previous = mark
	}
	return rates, nil
}

type sweepLedger struct {
	posted, pending money.Decimal
	credits         int
}

func (s sweepLedger) total() money.Decimal { return s.posted.Add(s.pending) }

// The book's cash already excludes the reserve and all interest. Only
// the posting event changes settled cash. Never force a stub-month credit.
func (s *sweepLedger) accrue(ts int64, cash, rate money.Decimal) error {
	if ts >= end || ts%day != 0 || cash.Sign() < 0 || rate.Sign() < 0 {
		return errInvalid
	}
	earned := s.total()
	total, err := money.Parse(earned.Add(cash.Add(earned).Mul(rate)).Fixed(30))
	if err != nil || total.Cmp(earned) < 0 {
		return errInvalid
	}
	s.pending = total.Sub(s.posted)
	if time.Unix(ts+day, 0).UTC().Day() == 1 && s.pending.Sign() > 0 {
		s.posted, s.pending = total, money.Decimal{}
		s.credits++
	}
	return nil
}

type SweepReport struct {
	Schema     string            `json:"schema"`
	Status     string            `json:"status"`
	Route      string            `json:"route"`
	Locked     bool              `json:"tier3_locked"`
	Holdout    bool              `json:"holdout_materialized"`
	Synthetic  bool              `json:"synthetic"`
	Width      int               `json:"batch_width"`
	Tapes      map[string]string `json:"tape_sha256"`
	Convention string            `json:"convention"`
	DSR        string            `json:"cumulative_dsr_note"`
	Rows       []SweepRow        `json:"rows"`
}

type SweepRow struct {
	Window       string  `json:"window"`
	Venue        string  `json:"venue"`
	Stress       int64   `json:"stress"`
	ID           string  `json:"id"`
	APY          string  `json:"apy_pct"`
	Observations int     `json:"observations"`
	ETFSessions  int     `json:"etf_sessions"`
	Days         int64   `json:"accrual_days"`
	Net          string  `json:"net_pct"`
	Delta        string  `json:"delta_net_pp"`
	SettledNet   string  `json:"settled_net_pct"`
	DD           string  `json:"max_dd_pct"`
	Calmar       *string `json:"calmar"`
	Idle         string  `json:"control_idle_pct"`
	Breaker      int     `json:"breaker_trips"`
	Sides        [2]int  `json:"strategy_sides_etf_crypto"`
	Fees         string  `json:"strategy_fees_usd"`
	Trades       int     `json:"sweep_trades"`
	SwitchFees   string  `json:"sweep_switch_fees_usd"`
	Lag          int     `json:"exit_lag_days"`
	Posted       string  `json:"posted_usd"`
	Pending      string  `json:"accrued_unposted_usd"`
	Credits      int     `json:"monthly_credits"`
	SettledIdle  string  `json:"settled_idle_ex_reserve_usd"`
}

type sweepPath struct {
	sweepLedger
	high, dd money.Decimal
}

// This performance mark includes unposted income. The actual breaker
// belongs to the shared Batch 51 account and never sees this mark.
func (p *sweepPath) mark(equity money.Decimal) {
	v := equity.Add(p.total())
	if v.Cmp(p.high) > 0 {
		p.high = v
	}
	if dd := one.Sub(v.Quo(p.high)); dd.Cmp(p.dd) > 0 {
		p.dd = dd
	}
}

func (r *SweepReport) compare(m overlayMarket, venue string, rates *[4]sweepYear) error {
	first, until, last := int64(start), int64(end), m.e.index[end-day]
	row := SweepRow{Window: "trainval", Venue: venue, Observations: len(m.dates), ETFSessions: len(m.e.index), SwitchFees: "0"}
	if m.first >= 0 {
		first, until, last = bearStart, bearEnd, m.first+len(m.dates)-1
		row.Window, row.ETFSessions = "bear_2022", len(m.dates)
	}
	row.Days = (until - first) / day
	for stress := int64(1); stress <= 3; stress++ {
		// A single immutable trade path isolates carry from sizing and timing.
		a := newBillAccount(m, stress, billRules[0])
		var paths [4]sweepPath
		for i := range paths {
			paths[i].high = money.Int(500)
		}
		n := 0
		cash := money.Int(450)
		for ts := first; ts < until; ts += day {
			open := n < len(m.dates) && ts == m.dates[n]
			if open {
				if err := a.advance(m, n, last); err != nil {
					return err
				}
				cash = a.books[0].cash.Add(a.books[1].cash)
				n++
			}
			for k := range paths {
				p := &paths[k]
				if err := p.accrue(ts, cash, rates[k][(ts-first)/day%365]); err != nil {
					return err
				}
				if open {
					p.mark(a.audit.Final)
				}
			}
		}
		if n != len(m.dates) || paths[0].dd != a.audit.MaxDD || cash.Add(money.Int(50)) != a.audit.Final ||
			a.books[0].held != "" || a.books[1].held != "" {
			return errInvalid
		}
		row.Stress, row.Breaker = stress, 0
		if a.audit.Halted {
			row.Breaker = 1
		}
		row.Idle = a.cashSum.Mul(money.Int(100)).Quo(a.equitySum).Fixed(18)
		row.Sides = [2]int{a.books[0].sides, a.books[1].sides}
		row.Fees = a.books[0].fees.Add(a.books[1].fees).Fixed(18)
		for k, p := range paths {
			row.ID, row.APY = sweepTerms[k].id, sweepTerms[k].pct
			row.Posted, row.Pending, row.Credits = p.posted.Fixed(18), p.pending.Fixed(18), p.credits
			row.SettledIdle = cash.Add(p.posted).Fixed(18)
			final := a.audit.Final.Add(p.total())
			row.Net = final.Sub(money.Int(500)).Quo(money.Int(5)).Fixed(18)
			row.SettledNet = final.Sub(p.pending).Sub(money.Int(500)).Quo(money.Int(5)).Fixed(18)
			row.Delta = p.total().Quo(money.Int(5)).Fixed(18)
			row.DD, row.Calmar = p.dd.Mul(money.Int(100)).Fixed(18), nil
			if ratio, ok := overlayCalmar(final, p.dd, row.Days); ok {
				s := ratio.Fixed(18)
				row.Calmar = &s
			}
			r.Rows = append(r.Rows, row)
		}
	}
	return nil
}

// SweepCarryScreen authenticates the Batch 39 staged exports (or its
// separately pinned synthetic fixture) before building any strategy.
func SweepCarryScreen(etf, cb, ap string) (SweepReport, error) {
	tapes, pins, err := readSwitchInputs([3]string{etf, cb, ap})
	if err != nil {
		return SweepReport{}, err
	}
	e, err := parse(tapes[0], false)
	if err != nil {
		return SweepReport{}, err
	}
	r := SweepReport{Schema: "gelt.batch53.usd-sweep-carry.v1", Status: "NOT_QUALIFIED", Route: Route,
		Locked: true, Synthetic: tapes[0].Source == "synthetic", Width: len(sweepTerms), Tapes: pins,
		Convention: "Effective APY, ACT/365 fixed, daily compounding, UTC month-end posting, $50 reserve excluded",
		DSR:        "Cumulative DSR is unknown. Four assumptions share the same trades."}
	var rates [4]sweepYear
	for k, term := range sweepTerms {
		rates[k], err = sweepRates(term.factor)
		if err != nil {
			return SweepReport{}, err
		}
	}
	sessions := tapes[0].Sessions
	first, _ := slices.BinarySearch(sessions, int64(bearStart))
	until, _ := slices.BinarySearch(sessions, int64(bearEnd))
	plan := planDefense(e, sessions, cappedCore)
	m := overlayMarket{e: e, first: first, dates: sessions[first:until], policy: pathPolicy{defense: &plan, window: 20}}
	if err := r.compare(m, "etf_only", &rates); err != nil {
		return SweepReport{}, err
	}
	m.first = -1
	m.dates = make([]int64, (end-start)/day)
	for i := range m.dates {
		m.dates[i] = start + int64(i)*day
	}
	for k, venue := range []string{"coinbase", "alpaca"} {
		m.c, err = parse(tapes[k+1], true)
		if err != nil {
			return SweepReport{}, err
		}
		m.c.volCap = true
		m.policy.gate = btcSignedGate(m.c.rows["BTC/USD"])
		if err := r.compare(m, venue, &rates); err != nil {
			return SweepReport{}, err
		}
	}
	return r, nil
}
