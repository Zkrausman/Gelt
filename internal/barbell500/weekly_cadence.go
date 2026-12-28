package barbell500

import (
	"errors"
	"slices"
	"time"

	"gelt/internal/money"
)

// ErrWeeklyParity rejects any account where immediate safety and the
// frozen comparator would produce different daily results.
var ErrWeeklyParity = errors.New("weekly daily control differs from frozen capped core")

type weeklyRule string

const (
	dailyBaseline weeklyRule = "daily_baseline"
	monWeekly     weeklyRule = "mon_weekly"
	wedWeekly     weeklyRule = "wed_weekly"
	friWeekly     weeklyRule = "fri_weekly"
)

var weeklyRules = [...]weeklyRule{dailyBaseline, monWeekly, wedWeekly, friWeekly}

type WeeklyReport struct {
	Schema         string            `json:"schema"`
	Status         string            `json:"status"`
	Route          string            `json:"route"`
	Locked         bool              `json:"tier3_locked"`
	Holdout        bool              `json:"holdout_materialized"`
	Synthetic      bool              `json:"synthetic"`
	EnforceBreaker bool              `json:"enforce_breaker"`
	Width          int               `json:"batch_width"`
	Tapes          map[string]string `json:"tape_sha256"`
	Rules          []weeklyRule      `json:"rules"`
	Rows           []weeklyRow       `json:"rows"`
	Attribution    []weeklyTrade     `json:"batch39_2022_2x_trades"`
}

type weeklyRow struct {
	Window  string        `json:"window"`
	Venue   string        `json:"venue"`
	Stress  int64         `json:"stress"`
	ID      weeklyRule    `json:"id"`
	Bars    int           `json:"observations"`
	Metrics switchMetrics `json:"metrics"`
	Delta   switchMetrics `json:"delta_vs_daily_baseline"`
}

// Use the pinned exchange calendar, including shortened weeks. Only dates,
// never future prices, determine the last session. A final partial week
// cannot fabricate a Friday rotation because the terminal open liquidates.
func (r weeklyRule) scheduled(sessions []int64, i int) bool {
	at := time.Unix(sessions[i], 0).UTC()
	y, w := at.ISOWeek()
	sameWeek := func(k int) bool {
		if k < 0 || k >= len(sessions) {
			return false
		}
		year, week := time.Unix(sessions[k], 0).UTC().ISOWeek()
		return year == y && week == w
	}
	switch r {
	case dailyBaseline:
		return true
	case monWeekly:
		return !sameWeek(i - 1)
	case wedWeekly:
		return at.Weekday() >= time.Wednesday && (!sameWeek(i-1) || time.Unix(sessions[i-1], 0).UTC().Weekday() < time.Wednesday)
	case friWeekly:
		return !sameWeek(i + 1)
	default:
		return false
	}
}

// The challenger already passed planDefense. A vetoed winner or an
// empty ranking exits to cash. An unsafe incumbent also exits immediately,
// even when a defensive challenger must wait until the next cash entry.
func (r weeklyRule) target(e panel, sessions []int64, i int, held, winner string) string {
	if winner == "" || held == "" || winner == held || r.scheduled(sessions, i) {
		return winner
	}
	if equityVeto(held, e.rows["SPY"], i) {
		return ""
	}
	return held
}

// Check both the opening mark and projected fees before committing a
// rotation. The full-size lead has two funded books and no bench orders.
// If costs alone would breach, restore the pre-trade books and settle flat
// at this same open. The control is never consulted after the halt.
func weeklyOpen(a *overlayAccount, m overlayMarket, n, j, i int) error {
	opening := a.lead.equity([2]int{j, i})
	if opening.Cmp(money.Int(425)) <= 0 || opening.Cmp(a.audit.high.Mul(money.MustParse("0.85"))) <= 0 {
		a.audit.Halted = true
	}
	before := *a
	left, right := *a.lead[0], *a.lead[1]
	if err := a.advance(m, n); err != nil {
		return err
	}
	if !before.audit.Halted && a.audit.Halted && (j >= 0 && a.lead[0].held != "" || i >= 0 && a.lead[1].held != "") {
		*a = before
		*a.lead[0], *a.lead[1] = left, right
		a.audit.Halted = true
		return a.advance(m, n)
	}
	return nil
}

func (r weeklyRule) replay(m overlayMarket, sessions []int64, stress int64) (switchRun, error) {
	a := switchRun{overlayAccount: newOverlay(m, overlayAllocations[0], stress)}
	a.audit.Stress = stress
	winners := m.policy.defense.symbols
	plan := defensePlan{variant: cappedCore, symbols: make([]string, len(winners))}
	m.policy.defense = &plan
	for n, ts := range m.dates {
		if ts >= end || ts%day != 0 || n > 0 && ts <= m.dates[n-1] {
			return switchRun{}, errCutoff
		}
		j, open := m.e.index[ts]
		i := -1
		if m.first >= 0 {
			j = m.first + n
		} else {
			if !open {
				j = -1
			}
			var ok bool
			if i, ok = m.c.index[ts]; !ok || i != n {
				return switchRun{}, errInvalid
			}
		}
		old := a.lead[0].held
		if j >= 0 {
			if j >= len(sessions) || sessions[j] != ts || j >= len(winners) {
				return switchRun{}, errInvalid
			}
			if !a.audit.Halted && n != len(m.dates)-1 {
				plan.symbols[j] = r.target(m.e, sessions, j, old, winners[j])
			}
		}
		if err := weeklyOpen(a.overlayAccount, m, n, j, i); err != nil {
			return switchRun{}, err
		}
		if held := a.lead[0].held; held != "" && old != "" && held != old {
			a.rotations++
		}
	}
	for _, b := range a.lead {
		if b.held != "" || !b.units.IsZero() || b.mark != b.cash {
			return switchRun{}, errInvalid
		}
	}
	days := int64(len(m.dates))
	if m.first >= 0 {
		days = 365
	}
	a.calmar, a.defined = overlayCalmar(a.audit.Final, a.audit.MaxDD, days)
	return a, nil
}

func (report *WeeklyReport) compare(m overlayMarket, sessions []int64, venue string, tiers [3]defenseTier) error {
	window := "trainval"
	if m.first >= 0 {
		window = "bear_2022"
	}
	for _, tier := range tiers {
		initial := switchRun{overlayAccount: newOverlay(m, overlayAllocations[0], tier.Stress), defined: true}
		initial.audit.Final = money.Int(500)
		var baseline switchRun
		for _, r := range weeklyRules {
			run, err := r.replay(m, sessions, tier.Stress)
			if err != nil {
				return err
			}
			if r == dailyBaseline {
				if !run.matches(tier.Run) {
					return ErrWeeklyParity
				}
				baseline = run
			}
			report.Rows = append(report.Rows, weeklyRow{window, venue, tier.Stress, r, len(m.dates), run.minus(initial), run.minus(baseline)})
		}
	}
	return nil
}

type weeklyTrade struct {
	Rule   string `json:"rule"`
	Symbol string `json:"symbol"`
	Entry  string `json:"entry_date"`
	Buy    string `json:"entry_open"`
	Exit   string `json:"exit_date"`
	Sell   string `json:"exit_open"`
	Fees   string `json:"fees_usd"`
	Net    string `json:"pnl_usd"`
}

// Trace only the two already published Batch 39 books at 2x in 2022.
// With constant sleeve limits there are no adds or trims. A rotation
// closes one lot and opens the next at the same session's adjusted opens.
func batch39Trades(m overlayMarket) ([]weeklyTrade, error) {
	var trades []weeklyTrade
	for _, rule := range switchRules[:2] {
		a := newOverlay(m, overlayAllocations[0], 2)
		frozen := m.policy.defense
		plan := defensePlan{variant: cappedCore, symbols: slices.Clone(frozen.symbols)}
		trace := m
		trace.policy.defense = &plan
		b := a.lead[0]
		var net, fees money.Decimal
		for n, ts := range m.dates {
			j := m.first + n
			old, entered, units := b.held, b.entered, b.units
			plan.symbols[j] = rule.target(m.e, j, entered, old, frozen.symbols[j])
			if err := a.advance(trace, n); err != nil {
				return nil, err
			}
			if old == "" || old == b.held {
				continue
			}
			buy, sell := m.e.rows[old][entered].open, m.e.rows[old][j].open
			cost := units.Mul(buy.Mul(b.buy).Add(sell.Mul(b.sell)))
			pnl := units.Mul(sell.Sub(buy)).Sub(cost)
			net, fees = net.Add(pnl), fees.Add(cost)
			trades = append(trades, weeklyTrade{rule.ID, old, time.Unix(m.dates[entered-m.first], 0).UTC().Format(time.DateOnly), buy.String(),
				time.Unix(ts, 0).UTC().Format(time.DateOnly), sell.String(), cost.String(), pnl.String()})
		}
		if b.held != "" || net != a.audit.Final.Sub(money.Int(500)) || fees != b.fees {
			return nil, errInvalid
		}
	}
	return trades, nil
}

// WeeklyCadenceScreen reuses Batch 39's calendar-first authenticated
// exports. All three complete calendar prefixes must match before prices.
func WeeklyCadenceScreen(etf, cb, ap string) (WeeklyReport, error) {
	tapes, pins, err := readSwitchInputs([3]string{etf, cb, ap})
	if err != nil {
		return WeeklyReport{}, err
	}
	return weeklyScreen(tapes, pins)
}

func weeklyScreen(tapes [3]Tape, pins map[string]string) (WeeklyReport, error) {
	for _, t := range tapes {
		for _, ts := range t.Sessions {
			if ts >= end {
				return WeeklyReport{}, errCutoff
			}
		}
	}
	e, err := parse(tapes[0], false)
	if err != nil {
		return WeeklyReport{}, err
	}
	var venues [2]panel
	for k := range venues {
		venues[k], err = parse(tapes[k+1], true)
		if err != nil {
			return WeeklyReport{}, err
		}
		venues[k].volCap = true
	}
	report := WeeklyReport{Schema: "gelt.batch41.weekly-cadence.v1", Status: "NOT_QUALIFIED", Route: Route, Locked: true,
		Synthetic: tapes[0].Source == "synthetic", EnforceBreaker: true, Width: len(weeklyRules), Rules: slices.Clone(weeklyRules[:]), Tapes: pins}
	sessions := tapes[0].Sessions
	plan := planDefense(e, sessions, cappedCore)
	bear, err := plan.bear(e, sessions)
	if err != nil {
		return WeeklyReport{}, err
	}
	first, _ := slices.BinarySearch(sessions, int64(bearStart))
	until, _ := slices.BinarySearch(sessions, int64(bearEnd))
	m := overlayMarket{e: e, first: first, dates: sessions[first:until], policy: pathPolicy{defense: &plan, window: 20}}
	if err := report.compare(m, sessions, "etf_only", bear.Tiers); err != nil {
		return WeeklyReport{}, err
	}
	report.Attribution, err = batch39Trades(m)
	if err != nil {
		return WeeklyReport{}, err
	}
	m.first = -1
	m.dates = make([]int64, (end-start)/day)
	for i := range m.dates {
		m.dates[i] = start + int64(i)*day
	}
	for k, venue := range []string{"coinbase", "alpaca"} {
		m.c = venues[k]
		m.policy.gate = btcSignedGate(m.c.rows["BTC/USD"])
		control, err := plan.combined(e, m.c, "invvol")
		if err != nil {
			return WeeklyReport{}, err
		}
		if err := report.compare(m, sessions, venue, control.Tiers); err != nil {
			return WeeklyReport{}, err
		}
	}
	return report, nil
}
