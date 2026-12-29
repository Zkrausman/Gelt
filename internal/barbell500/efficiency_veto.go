package barbell500

import (
	"errors"
	"slices"

	"gelt/internal/money"
)

// efficiency20 uses the 21 completed closes immediately before open i.
// An incomplete window cannot clear any positive entry threshold.
func efficiency20(rows []bar, i int) money.Decimal {
	if i < 21 || i > len(rows) {
		return money.Decimal{}
	}
	closes := rows[i-21 : i]
	var path money.Decimal
	for k := 1; k < len(closes); k++ {
		path = path.Add(closes[k].close.Sub(closes[k-1].close).Abs())
	}
	if path.IsZero() {
		return money.Decimal{}
	}
	return closes[20].close.Sub(closes[0].close).Abs().Quo(path)
}

type efficiencyRule struct {
	ID      string        `json:"id"`
	Minimum money.Decimal `json:"minimum_er20"`
}

var efficiencyRules = [...]efficiencyRule{
	{"control_capped_core", money.Decimal{}},
	{"er20_020", money.MustParse("0.20")},
	{"er20_025", money.MustParse("0.25")},
	{"er20_030", money.MustParse("0.30")},
}

// winner is already SPY-filtered. An empty target exits immediately,
// including a failed rotation. A continuing position needs no ER test.
func (r efficiencyRule) target(e panel, j int, held, winner string) (string, bool) {
	if r.Minimum.IsZero() || winner == "" || winner == held {
		return winner, false
	}
	if efficiency20(e.rows[winner], j).Cmp(r.Minimum) < 0 {
		return "", true
	}
	return winner, false
}

type EfficiencyReport struct {
	Schema         string            `json:"schema"`
	Status         string            `json:"status"`
	Route          string            `json:"route"`
	Locked         bool              `json:"tier3_locked"`
	Holdout        bool              `json:"holdout_materialized"`
	Synthetic      bool              `json:"synthetic"`
	EnforceBreaker bool              `json:"enforce_breaker"`
	Width          int               `json:"batch_width"`
	Tapes          map[string]string `json:"tape_sha256"`
	Rules          []efficiencyRule  `json:"rules"`
	Rows           []efficiencyRow   `json:"rows"`
	Concordance    []efficiencyPair  `json:"venue_concordance"`
}

type efficiencyRow struct {
	Window  string        `json:"window"`
	Venue   string        `json:"venue"`
	Stress  int64         `json:"stress"`
	ID      string        `json:"id"`
	Bars    int           `json:"observations"`
	Vetoes  int           `json:"er_vetoes"`
	Metrics switchMetrics `json:"metrics"`
	Delta   switchMetrics `json:"delta_vs_control"`
}

// Concordance compares exact directions of changes against each
// venue's own control. Zero agrees only with another zero.
type efficiencyPair struct {
	Stress int64  `json:"stress"`
	ID     string `json:"id"`
	Net    bool   `json:"same_net_direction"`
	DD     bool   `json:"same_dd_direction"`
}

type efficiencyRun struct {
	switchRun
	vetoes int
}

func (r efficiencyRule) replay(m overlayMarket, stress int64) (efficiencyRun, error) {
	a := efficiencyRun{switchRun: switchRun{overlayAccount: newOverlay(m, overlayAllocations[0], stress)}}
	a.audit.Stress = stress
	winners := m.policy.defense.symbols
	// Each account supplies its actual holding. A rejected entry is
	// reconsidered from cash even if the ranking stays unchanged.
	plan := defensePlan{variant: cappedCore, symbols: make([]string, len(winners))}
	m.policy.defense = &plan
	for n, ts := range m.dates {
		j, open := m.e.index[ts]
		i := -1
		if m.first >= 0 {
			j = m.first + n
		} else {
			if !open {
				j = -1
			}
			i = n // parse enforces the contiguous Train+Val calendar
		}
		held := a.lead[0].held
		veto := false
		if j >= 0 && !a.audit.Halted && n < len(m.dates)-1 {
			plan.symbols[j], veto = r.target(m.e, j, held, winners[j])
		}
		// Shared immediate opening and fee checks precede commitment.
		if err := weeklyOpen(a.overlayAccount, m, n, j, i); err != nil {
			return efficiencyRun{}, err
		}
		if veto && !a.audit.Halted {
			a.vetoes++
		}
		if next := a.lead[0].held; held != "" && next != "" && next != held {
			a.rotations++
		}
	}
	for _, b := range a.lead {
		if b.held != "" || !b.units.IsZero() || b.mark != b.cash {
			return efficiencyRun{}, errInvalid
		}
	}
	days := int64(len(m.dates))
	if m.first >= 0 {
		days = 365
	}
	a.calmar, a.defined = overlayCalmar(a.audit.Final, a.audit.MaxDD, days)
	return a, nil
}

var ErrEfficiencyParity = errors.New("efficiency control differs from frozen capped core")

func (report *EfficiencyReport) compare(m overlayMarket, venue string, tiers [3]defenseTier) error {
	window := "trainval"
	if m.first >= 0 {
		window = "bear_2022"
	}
	for _, tier := range tiers {
		initial := switchRun{overlayAccount: newOverlay(m, overlayAllocations[0], tier.Stress), defined: true}
		initial.audit.Final = money.Int(500)
		var control switchRun
		for k, r := range efficiencyRules {
			run, err := r.replay(m, tier.Stress)
			if err != nil {
				return err
			}
			if k == 0 {
				if !run.matches(tier.Run) {
					return ErrEfficiencyParity
				}
				control = run.switchRun
			}
			report.Rows = append(report.Rows, efficiencyRow{
				Window: window, Venue: venue, Stress: tier.Stress, ID: r.ID, Bars: len(m.dates), Vetoes: run.vetoes,
				Metrics: run.minus(initial), Delta: run.minus(control),
			})
		}
	}
	return nil
}

// switchMetrics uses canonical exact Decimal strings, including fractions.
func efficiencyDirection(s string) int {
	if s == "0" {
		return 0
	}
	if s[0] == '-' {
		return -1
	}
	return 1
}

func (report *EfficiencyReport) pairVenues() {
	type key struct {
		id     string
		stress int64
	}
	cb := make(map[key]switchMetrics)
	for _, row := range report.Rows {
		if row.ID == efficiencyRules[0].ID {
			continue
		}
		k := key{row.ID, row.Stress}
		switch row.Venue {
		case "coinbase":
			cb[k] = row.Delta
		case "alpaca":
			other := cb[k]
			report.Concordance = append(report.Concordance, efficiencyPair{row.Stress, row.ID,
				efficiencyDirection(other.Net) == efficiencyDirection(row.Delta.Net),
				efficiencyDirection(other.DD) == efficiencyDirection(row.Delta.DD)})
		}
	}
}

// EfficiencyVetoScreen accepts only the calendar-first Batch 39 exports
// or their pinned synthetic counterparts. No generic tape or path fallback.
func EfficiencyVetoScreen(etf, cb, ap string) (EfficiencyReport, error) {
	tapes, pins, err := readSwitchInputs([3]string{etf, cb, ap})
	if err != nil {
		return EfficiencyReport{}, err
	}
	return efficiencyScreen(tapes, pins)
}

func efficiencyScreen(tapes [3]Tape, pins map[string]string) (EfficiencyReport, error) {
	for _, t := range tapes {
		for _, ts := range t.Sessions {
			if ts >= end {
				return EfficiencyReport{}, errCutoff
			}
		}
	}
	var panels [3]panel
	for k, t := range tapes {
		p, err := parse(t, k != 0)
		if err != nil {
			return EfficiencyReport{}, err
		}
		p.volCap = k != 0
		panels[k] = p
	}
	report := EfficiencyReport{Schema: "gelt.batch45.efficiency-veto.v1", Status: "NOT_QUALIFIED", Route: Route, Locked: true,
		Synthetic: tapes[0].Source == "synthetic", EnforceBreaker: true, Width: len(efficiencyRules), Rules: slices.Clone(efficiencyRules[:]), Tapes: pins}
	e, sessions := panels[0], tapes[0].Sessions
	plan := planDefense(e, sessions, cappedCore)
	bear, err := plan.bear(e, sessions)
	if err != nil {
		return EfficiencyReport{}, err
	}
	first, _ := slices.BinarySearch(sessions, int64(bearStart))
	until, _ := slices.BinarySearch(sessions, int64(bearEnd))
	m := overlayMarket{e: e, first: first, dates: sessions[first:until], policy: pathPolicy{defense: &plan, window: 20}}
	if err := report.compare(m, "etf_only", bear.Tiers); err != nil {
		return EfficiencyReport{}, err
	}
	for k, venue := range []string{"coinbase", "alpaca"} {
		m.first, m.dates, m.c = -1, tapes[k+1].Sessions, panels[k+1]
		m.policy.gate = btcSignedGate(m.c.rows["BTC/USD"])
		baseline, err := plan.combined(e, m.c, "invvol")
		if err != nil {
			return EfficiencyReport{}, err
		}
		if err := report.compare(m, venue, baseline.Tiers); err != nil {
			return EfficiencyReport{}, err
		}
	}
	report.pairVenues()
	return report, nil
}
