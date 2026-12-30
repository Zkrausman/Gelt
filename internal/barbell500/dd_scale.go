//go:build legacy_batches

package barbell500

import (
	"errors"
	"slices"

	"gelt/internal/money"
)

type ddRule struct {
	ID      string `json:"id"`
	Percent int64  `json:"step_down_pct"`
}

var ddRules = [...]ddRule{
	{"control_capped_core", 0},
	{"dd_04", 4},
	{"dd_06", 6},
	{"dd_08", 8},
}

var halfETF = money.MustParse("112.50")

// DDScaleReport contains exact rational metrics. A zero threshold disables
// the intervention and must reproduce the frozen capped-core accounts.
type DDScaleReport struct {
	Schema         string            `json:"schema"`
	Status         string            `json:"status"`
	Route          string            `json:"route"`
	Locked         bool              `json:"tier3_locked"`
	Holdout        bool              `json:"holdout_materialized"`
	Synthetic      bool              `json:"synthetic"`
	EnforceBreaker bool              `json:"enforce_breaker"`
	Width          int               `json:"batch_width"`
	Tapes          map[string]string `json:"tape_sha256"`
	Rules          []ddRule          `json:"rules"`
	Rows           []ddRow           `json:"rows"`
	Concordance    []efficiencyPair  `json:"venue_concordance"`
}

type ddRow struct {
	Window   string        `json:"window"`
	Venue    string        `json:"venue"`
	Stress   int64         `json:"stress"`
	ID       string        `json:"id"`
	Bars     int           `json:"observations"`
	Episodes int           `json:"step_down_episodes"`
	Restores int           `json:"restores"`
	Trims    int           `json:"reduced_cap_trims"`
	Refused  int           `json:"floor_cash_opens"`
	Metrics  switchMetrics `json:"metrics"`
	Delta    switchMetrics `json:"delta_vs_control"`
}

type ddAccount struct {
	switchRun
	rule                               ddRule
	peak                               money.Decimal
	reduced                            bool
	episodes, restores, trims, refused int
}

func newDDAccount(m overlayMarket, r ddRule, stress int64) *ddAccount {
	lead := newOverlay(m, overlayAllocations[0], stress)
	lead.audit.Stress = stress
	return &ddAccount{switchRun: switchRun{overlayAccount: lead}, rule: r, peak: capUSD}
}

// Use the opening mark of actual holdings plus the ETF book's own cash.
// Costs already paid are in cash. Only settled post-cost marks raise peak.
// A recovery must survive the proposed fill costs as well.
func (a *ddAccount) project(index [2]int, targets [2]string, resize bool) (invBooks, bool, error) {
	left, right := *a.lead[0], *a.lead[1]
	books := invBooks{&left, &right}
	j := index[0]
	if j < 0 || a.rule.Percent == 0 {
		return books, a.reduced, books.execute(index, targets, a.limits, resize)
	}
	equity := left.value(j)
	cross := equity.Mul(money.Int(100)).Cmp(a.peak.Mul(money.Int(100-a.rule.Percent))) <= 0
	if !a.reduced && !cross {
		return books, false, books.execute(index, targets, a.limits, resize)
	}

	// Never expose the released ETF cash to invBooks.transfer. An empty,
	// zero-limit counterpart lets crypto honor its original resize and
	// entry constraints entirely from its own funds, including on recovery.
	isolated := invBooks{&sleeve{}, &right}
	if err := isolated.execute([2]int{-1, index[1]}, [2]string{"", targets[1]}, invLimits{{}, a.limits[1]}, resize); err != nil {
		return invBooks{}, false, err
	}
	// Use the same strict SPY test as for an equity candidate. It gates
	// recovery even when the current winner is defensive. Never substitute
	// an unheld fund's appreciation for an actual sleeve high.
	if a.reduced && left.held != "" && equity.Cmp(a.peak) > 0 && !equityVeto("QQQ", left.rows["SPY"], j) {
		if err := rebalanceTarget(&left, j, targets[0], a.limits[0]); err != nil {
			return invBooks{}, false, err
		}
		if left.mark.Cmp(a.peak) > 0 {
			return books, false, nil
		}
		left = *a.lead[0]
	}
	// The gross cap also applies to continuing holdings. The existing
	// target executor enforces $10 minimum sales and the $100 gross buy floor.
	return books, true, rebalanceTarget(&left, j, targets[0], halfETF)
}

func (a *ddAccount) advanceDD(m overlayMarket, n int, index [2]int) error {
	ts := m.dates[n]
	j, i := index[0], index[1]
	before := a.lead.equity(index)
	breach := func(v money.Decimal) bool {
		return v.Cmp(money.Int(425)) <= 0 || v.Cmp(a.audit.high.Mul(money.MustParse("0.85"))) <= 0
	}
	old := a.lead[0].held
	fees := a.lead[0].fees.Add(a.lead[1].fees)
	a.audit.Halted = a.audit.Halted || breach(before)
	terminal := n == len(m.dates)-1
	if !terminal && !a.audit.Halted {
		var targets [2]string
		if j >= 0 {
			targets[0] = m.policy.defense.symbols[j]
		}
		resize := false
		if i >= 0 {
			targets[1] = m.policy.choose(m.c, i, a.lead[1].held)
			atHigh := a.audit.Final == a.audit.high && before.Cmp(a.audit.high) >= 0
			var err error
			resize, err = a.ctrl.step(index, targets[0], atHigh, m.policy)
			if err != nil {
				return err
			}
			if resize {
				a.limits = a.ctrl.limits
			}
		}
		proposed, down, err := a.project(index, targets, resize)
		if err != nil {
			return err
		}
		if breach(proposed.equity(index)) {
			a.audit.Halted = true
		} else {
			if down && !a.reduced {
				a.episodes++
			}
			if !down && a.reduced {
				a.restores++
			}
			if down && j >= 0 && old != "" && old == targets[0] && proposed[0].units.Cmp(a.lead[0].units) < 0 {
				a.trims++
			}
			if targets[0] != "" && proposed[0].held == "" {
				a.refused++
			}
			a.reduced = down
			a.lead = proposed
		}
	}
	if terminal || a.audit.Halted {
		if err := a.lead.execute(index, [2]string{}, a.limits, false); err != nil {
			return err
		}
	}
	left, right := a.lead[0], a.lead[1]
	value := a.lead.equity(index)
	if value.Add(left.fees.Add(right.fees).Sub(fees)) != before || left.cash.Sign() < 0 || right.cash.Sign() < 0 ||
		a.limits[0].Cmp(capUSD) > 0 || a.limits[0].Add(a.limits[1]).Cmp(money.Int(450)) > 0 {
		return errInvalid
	}
	if j >= 0 && left.mark.Cmp(a.peak) > 0 {
		a.peak = left.mark
	}
	if old != "" && left.held != "" && left.held != old {
		a.rotations++
	}
	if err := a.audit.record(ts, value); err != nil {
		return err
	}
	a.audit.Halted = a.audit.Halted || a.audit.hard || a.audit.peak
	return nil
}

func (a *ddAccount) replayDD(m overlayMarket) error {
	for n, ts := range m.dates {
		j, open := m.e.index[ts]
		i := -1
		if m.first >= 0 {
			j = m.first + n
		} else {
			if !open {
				j = -1
			}
			i = n // parse authenticated a contiguous UTC calendar
		}
		if err := a.advanceDD(m, n, [2]int{j, i}); err != nil {
			return err
		}
	}
	for _, b := range a.lead {
		if b.held != "" || !b.units.IsZero() || b.cash != b.mark {
			return errInvalid
		}
	}
	days := int64(len(m.dates))
	if m.first >= 0 {
		days = 365
	}
	a.calmar, a.defined = overlayCalmar(a.audit.Final, a.audit.MaxDD, days)
	return nil
}

var ErrDDScaleParity = errors.New("drawdown control differs from frozen capped core")

func (report *DDScaleReport) compare(m overlayMarket, venue string, tiers [3]defenseTier) error {
	window := "trainval"
	if m.first >= 0 {
		window = "bear_2022"
	}
	for _, tier := range tiers {
		initial := newDDAccount(m, ddRules[0], tier.Stress)
		initial.audit.Final, initial.defined = money.Int(500), true
		var control switchRun
		for k, rule := range ddRules {
			a := newDDAccount(m, rule, tier.Stress)
			if err := a.replayDD(m); err != nil {
				return err
			}
			// No step means no change, including every cost and fill count.
			if a.episodes == 0 && !a.matches(tier.Run) {
				return ErrDDScaleParity
			}
			if k == 0 {
				if a.episodes != 0 {
					return ErrDDScaleParity
				}
				control = a.switchRun
			}
			report.Rows = append(report.Rows, ddRow{
				Window: window, Venue: venue, Stress: tier.Stress, ID: rule.ID, Bars: len(m.dates),
				Episodes: a.episodes, Restores: a.restores, Trims: a.trims, Refused: a.refused,
				Metrics: a.minus(initial.switchRun), Delta: a.minus(control),
			})
		}
	}
	return nil
}

// DDScaleScreen authenticates all three calendar prefixes before prices.
func DDScaleScreen(etf, cb, ap string) (DDScaleReport, error) {
	tapes, pins, err := readSwitchInputs([3]string{etf, cb, ap})
	if err != nil {
		return DDScaleReport{}, err
	}
	return ddScreen(tapes, pins)
}

func ddScreen(tapes [3]Tape, pins map[string]string) (DDScaleReport, error) {
	for _, t := range tapes {
		for _, ts := range t.Sessions {
			if ts >= end {
				return DDScaleReport{}, errCutoff
			}
		}
	}
	var panels [3]panel
	for k, t := range tapes {
		p, err := parse(t, k != 0)
		if err != nil {
			return DDScaleReport{}, err
		}
		p.volCap = k != 0
		panels[k] = p
	}
	report := DDScaleReport{Schema: "gelt.batch46.dd-scale.v1", Status: "NOT_QUALIFIED", Route: Route, Locked: true,
		Synthetic: tapes[0].Source == "synthetic", EnforceBreaker: true, Width: len(ddRules), Rules: slices.Clone(ddRules[:]), Tapes: pins}
	e, sessions := panels[0], tapes[0].Sessions
	plan := planDefense(e, sessions, cappedCore)
	bear, err := plan.bear(e, sessions)
	if err != nil {
		return DDScaleReport{}, err
	}
	first, _ := slices.BinarySearch(sessions, int64(bearStart))
	until, _ := slices.BinarySearch(sessions, int64(bearEnd))
	m := overlayMarket{e: e, first: first, dates: sessions[first:until], policy: pathPolicy{defense: &plan, window: 20}}
	if err := report.compare(m, "etf_only", bear.Tiers); err != nil {
		return DDScaleReport{}, err
	}
	var coinbase []ddRow
	for k, venue := range []string{"coinbase", "alpaca"} {
		m.first, m.dates, m.c = -1, tapes[k+1].Sessions, panels[k+1]
		m.policy.gate = btcSignedGate(m.c.rows["BTC/USD"])
		baseline, err := plan.combined(e, m.c, "invvol")
		if err != nil {
			return DDScaleReport{}, err
		}
		offset := len(report.Rows)
		if err := report.compare(m, venue, baseline.Tiers); err != nil {
			return DDScaleReport{}, err
		}
		if k == 0 {
			coinbase = report.Rows[offset:]
			continue
		}
		for i, row := range report.Rows[offset:] {
			if row.ID == ddRules[0].ID {
				continue
			}
			other := coinbase[i]
			if other.ID != row.ID || other.Stress != row.Stress {
				return DDScaleReport{}, errInvalid
			}
			report.Concordance = append(report.Concordance, efficiencyPair{row.Stress, row.ID,
				efficiencyDirection(other.Delta.Net) == efficiencyDirection(row.Delta.Net),
				efficiencyDirection(other.Delta.DD) == efficiencyDirection(row.Delta.DD)})
		}
	}
	return report, nil
}
