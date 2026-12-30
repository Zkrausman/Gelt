//go:build legacy_batches

package barbell500

import (
	"slices"

	"gelt/internal/money"
)

type plateauRule struct {
	ID      string        `json:"id"`
	Period  int           `json:"changes"`
	Minimum money.Decimal `json:"minimum_er"`
}

// Only the last four rows are new trials. The first two are frozen references.
func plateauRules() []plateauRule {
	return []plateauRule{
		{efficiencyRules[0].ID, 0, efficiencyRules[0].Minimum},
		{efficiencyRules[1].ID, 20, efficiencyRules[1].Minimum},
		{"er15_020", 15, money.MustParse("0.20")},
		{"er25_020", 25, money.MustParse("0.20")},
		{"er20_015", 20, money.MustParse("0.15")},
		{"er20_022", 20, money.MustParse("0.22")},
	}
}

type plateauRow struct {
	efficiencyRow
	Center    switchMetrics `json:"delta_vs_center"`
	VetoDelta int           `json:"er_vetoes_vs_center"`
}

type EfficiencyPlateauReport struct {
	Schema         string            `json:"schema"`
	Status         string            `json:"status"`
	Route          string            `json:"route"`
	Locked         bool              `json:"tier3_locked"`
	Holdout        bool              `json:"holdout_materialized"`
	Synthetic      bool              `json:"synthetic"`
	EnforceBreaker bool              `json:"enforce_breaker"`
	Neighbors      int               `json:"neighbor_count"`
	Tapes          map[string]string `json:"tape_sha256"`
	Rules          []plateauRule     `json:"rules"`
	Rows           []plateauRow      `json:"rows"`
	Concordance    []efficiencyPair  `json:"venue_concordance"`
}

// At open j the last observable close is j-1. Compare the exact
// displacement and minimum path fraction without rounding a quotient.
func (r plateauRule) admits(rows []bar, j int) bool {
	if j <= r.Period || j > len(rows) {
		return false
	}
	closes := rows[j-r.Period-1 : j]
	var path money.Decimal
	for i := 1; i < len(closes); i++ {
		path = path.Add(closes[i].close.Sub(closes[i-1].close).Abs())
	}
	move := closes[r.Period].close.Sub(closes[0].close).Abs()
	return !path.IsZero() && move.Cmp(path.Mul(r.Minimum)) >= 0
}

func (r plateauRule) replay(m overlayMarket, stress int64) (efficiencyRun, error) {
	// Reuse Batch 45 verbatim for the control and every 20-change rule.
	if r.Period == 0 || r.Period == 20 {
		return (efficiencyRule{ID: r.ID, Minimum: r.Minimum}).replay(m, stress)
	}
	a := efficiencyRun{switchRun: switchRun{overlayAccount: newOverlay(m, overlayAllocations[0], stress)}}
	a.audit.Stress = stress
	winners := m.policy.defense.symbols
	// planDefense has already vetoed unsafe equity candidates. Never
	// carry the incumbent through a cash signal or a rejected rotation.
	plan := defensePlan{variant: cappedCore, symbols: make([]string, len(winners))}
	m.policy.defense = &plan
	for n, ts := range m.dates {
		j, open := m.e.index[ts]
		i := n
		if m.first >= 0 {
			j, i = m.first+n, -1
		} else if !open {
			j = -1
		}
		held := a.lead[0].held
		blocked := false
		if j >= 0 && !a.audit.Halted && n+1 < len(m.dates) {
			winner := winners[j]
			blocked = winner != "" && winner != held && !r.admits(m.e.rows[winner], j)
			if !blocked {
				plan.symbols[j] = winner
			}
		}
		if err := weeklyOpen(a.overlayAccount, m, n, j, i); err != nil {
			return efficiencyRun{}, err
		}
		if blocked && !a.audit.Halted {
			a.vetoes++
		}
		if next := a.lead[0].held; held != "" && next != "" && held != next {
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

func (report *EfficiencyPlateauReport) compare(m overlayMarket, venue string, tiers [3]defenseTier) error {
	window := "trainval"
	if m.first >= 0 {
		window = "bear_2022"
	}
	for _, tier := range tiers {
		initial := switchRun{overlayAccount: newOverlay(m, overlayAllocations[0], tier.Stress), defined: true}
		initial.audit.Final = money.Int(500)
		runs := make([]efficiencyRun, len(report.Rules))
		for k, r := range report.Rules {
			run, err := r.replay(m, tier.Stress)
			if err != nil {
				return err
			}
			if k == 0 && !run.matches(tier.Run) {
				return ErrEfficiencyParity
			}
			runs[k] = run
		}
		control, center := runs[0], runs[1]
		for k, run := range runs {
			row := efficiencyRow{
				Window: window, Venue: venue, Stress: tier.Stress, ID: report.Rules[k].ID,
				Bars: len(m.dates), Vetoes: run.vetoes,
				Metrics: run.minus(initial), Delta: run.minus(control.switchRun),
			}
			report.Rows = append(report.Rows, plateauRow{row, run.minus(center.switchRun), run.vetoes - center.vetoes})
		}
	}
	return nil
}

// EfficiencyPlateauScreen authenticates the three complete calendars
// before reading prices. No user-supplied periods or thresholds.
func EfficiencyPlateauScreen(etf, cb, ap string) (EfficiencyPlateauReport, error) {
	tapes, pins, err := readSwitchInputs([3]string{etf, cb, ap})
	if err != nil {
		return EfficiencyPlateauReport{}, err
	}
	return plateauScreen(tapes, pins)
}

func plateauScreen(tapes [3]Tape, pins map[string]string) (EfficiencyPlateauReport, error) {
	for _, t := range tapes {
		for _, ts := range t.Sessions {
			if ts >= end {
				return EfficiencyPlateauReport{}, errCutoff
			}
		}
	}
	var panels [3]panel
	for k, t := range tapes {
		p, err := parse(t, k != 0)
		if err != nil {
			return EfficiencyPlateauReport{}, err
		}
		p.volCap = k != 0
		panels[k] = p
	}
	rules := plateauRules()
	report := EfficiencyPlateauReport{Schema: "gelt.batch47.er20-plateau.v1", Status: "NOT_QUALIFIED", Route: Route, Locked: true,
		Synthetic: tapes[0].Source == "synthetic", EnforceBreaker: true, Neighbors: len(rules) - 2, Rules: rules, Tapes: pins}
	e, sessions := panels[0], tapes[0].Sessions
	plan := planDefense(e, sessions, cappedCore)
	bear, err := plan.bear(e, sessions)
	if err != nil {
		return EfficiencyPlateauReport{}, err
	}
	first, _ := slices.BinarySearch(sessions, int64(bearStart))
	until, _ := slices.BinarySearch(sessions, int64(bearEnd))
	m := overlayMarket{e: e, first: first, dates: sessions[first:until], policy: pathPolicy{defense: &plan, window: 20}}
	if err := report.compare(m, "etf_only", bear.Tiers); err != nil {
		return EfficiencyPlateauReport{}, err
	}
	for k, venue := range []string{"coinbase", "alpaca"} {
		m.first, m.dates, m.c = -1, tapes[k+1].Sessions, panels[k+1]
		m.policy.gate = btcSignedGate(m.c.rows["BTC/USD"])
		baseline, err := plan.combined(e, m.c, "invvol")
		if err != nil {
			return EfficiencyPlateauReport{}, err
		}
		if err := report.compare(m, venue, baseline.Tiers); err != nil {
			return EfficiencyPlateauReport{}, err
		}
	}
	var pairs EfficiencyReport
	for _, row := range report.Rows {
		pairs.Rows = append(pairs.Rows, row.efficiencyRow)
	}
	pairs.pairVenues()
	report.Concordance = pairs.Concordance
	return report, nil
}
