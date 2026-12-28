package barbell500

import (
	"slices"

	"gelt/internal/money"
)

type switchRule struct {
	ID     string `json:"id"`
	Hold   int    `json:"min_hold_sessions"`
	Margin int    `json:"score_margin_pct"`
}

var switchRules = [...]switchRule{
	{"baseline_1d", 1, 0},
	{"min_hold_5d", 5, 0},
	{"score_margin_25pct", 1, 25},
	{"min_hold_5d_margin_25pct", 5, 25},
}

// challenger is the frozen winner after the SPY veto. Cash exits and
// a veto on the incumbent take precedence over both retention tests.
func (r switchRule) target(e panel, i, entered int, held, challenger string) string {
	if challenger == "" || held == "" || challenger == held || equityVeto(held, e.rows["SPY"], i) {
		return challenger
	}
	if i-entered < r.Hold {
		return held
	}
	if r.Margin != 0 {
		next, current := lowVolScore(e.rows[challenger], i), lowVolScore(e.rows[held], i)
		if !r.clears(next, current) {
			return held
		}
	}
	return challenger
}

func (r switchRule) clears(next, current money.Decimal) bool {
	return next.Mul(money.Int(100)).Cmp(current.Mul(money.Int(int64(100+r.Margin)))) >= 0
}

type HysteresisReport struct {
	Schema         string            `json:"schema"`
	Status         string            `json:"status"`
	Route          string            `json:"route"`
	Locked         bool              `json:"tier3_locked"`
	Synthetic      bool              `json:"synthetic"`
	EnforceBreaker bool              `json:"enforce_breaker"`
	Tapes          map[string]string `json:"tape_sha256"`
	Rules          []switchRule      `json:"rules"`
	Rows           []switchRow       `json:"rows"`
}

type switchRow struct {
	Window  string        `json:"window"`
	Venue   string        `json:"venue"`
	Stress  int64         `json:"stress"`
	ID      string        `json:"id"`
	Bars    int           `json:"observations"`
	Metrics switchMetrics `json:"metrics"`
	Delta   switchMetrics `json:"delta_vs_baseline_1d"`
}

// Exact rational strings also accommodate differences with denominators
// longer than the journal's single-value limit.
type switchMetrics struct {
	Switches  int     `json:"etf_switches"`
	Rotations int     `json:"etf_to_etf"`
	Fees      string  `json:"etf_fees_usd"`
	Net       string  `json:"net_pct"`
	DD        string  `json:"max_dd_pct"`
	Calmar    *string `json:"calmar"`
	Trips     int     `json:"breaker_trips"`
}

type switchRun struct {
	*overlayAccount
	rotations int
	calmar    money.Decimal
	defined   bool
}

func (a switchRun) minus(b switchRun) switchMetrics {
	x, y := a.lead[0], b.lead[0]
	v := switchMetrics{
		Switches: x.switches - y.switches, Rotations: a.rotations - b.rotations,
		Fees: x.fees.Sub(y.fees).String(),
		Net:  a.audit.Final.Sub(b.audit.Final).Quo(money.Int(5)).String(),
		DD:   a.audit.MaxDD.Sub(b.audit.MaxDD).Mul(money.Int(100)).String(),
	}
	if a.defined && b.defined {
		value := a.calmar.Sub(b.calmar).String()
		v.Calmar = &value
	}
	if a.audit.Halted {
		v.Trips++
	}
	if b.audit.Halted {
		v.Trips--
	}
	return v
}

// Feed the current open's decision into the frozen full-size lead. Track
// actual entry changes separately because an InvVol add updates sleeve.entered.
func (r switchRule) replay(m overlayMarket, stress int64) (switchRun, error) {
	a := switchRun{overlayAccount: newOverlay(m, overlayAllocations[0], stress)}
	frozen := m.policy.defense.symbols
	plan := defensePlan{variant: cappedCore, symbols: make([]string, len(frozen))}
	m.policy.defense = &plan
	entered := -1
	for n, ts := range m.dates {
		i, open := m.e.index[ts]
		if m.first >= 0 {
			i, open = m.first+n, true
		}
		old := a.lead[0].held
		if open && !a.audit.Halted && n != len(m.dates)-1 {
			plan.symbols[i] = r.target(m.e, i, entered, old, frozen[i])
		}
		if err := a.advance(m, n); err != nil {
			return switchRun{}, err
		}
		if held := a.lead[0].held; old != held && held != "" {
			entered = i
			if old != "" {
				a.rotations++
			}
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

func (a switchRun) matches(r Run) bool {
	if a.audit.Final != r.Final || a.audit.MaxDD != r.MaxDD || a.audit.Halted != r.Halted ||
		!slices.Equal(a.audit.Hard, r.Hard) || !slices.Equal(a.audit.Peak, r.Peak) {
		return false
	}
	for i, b := range a.lead {
		if b.switches != r.Switches[i] || b.fees != r.Fees[i] || b.sides != r.Sides[i] {
			return false
		}
	}
	return true
}

func (report *HysteresisReport) compare(m overlayMarket, venue string, tiers [3]defenseTier) error {
	window := "trainval"
	if m.first >= 0 {
		window = "bear_2022"
	}
	for _, tier := range tiers {
		var base switchRun
		initial := switchRun{overlayAccount: newOverlay(m, overlayAllocations[0], tier.Stress), defined: true}
		initial.audit.Final = money.Int(500)
		for k, rule := range switchRules {
			run, err := rule.replay(m, tier.Stress)
			if err != nil {
				return err
			}
			if k == 0 {
				if !run.matches(tier.Run) {
					return errInvalid
				}
				base = run
			}
			report.Rows = append(report.Rows, switchRow{window, venue, tier.Stress, rule.ID, len(m.dates), run.minus(initial), run.minus(base)})
		}
	}
	return nil
}

// ScreenETFHysteresis accepts only the three private authenticated exports
// or their fully synthetic equivalents. Validate every tape before scoring.
func ScreenETFHysteresis(etf, cb, ap string) (HysteresisReport, error) {
	s, pins, synthetic, err := loadCore(etf, cb, ap)
	if err != nil {
		return HysteresisReport{}, err
	}
	report := HysteresisReport{"gelt.batch39.etf-hysteresis.v1", "NOT_QUALIFIED", Route, true, synthetic, true, pins, slices.Clone(switchRules[:]), nil}
	plan := planDefense(s.e, s.sessions, cappedCore)
	bear, err := plan.bear(s.e, s.sessions)
	if err != nil {
		return HysteresisReport{}, err
	}
	first, _ := slices.BinarySearch(s.sessions, int64(bearStart))
	until, _ := slices.BinarySearch(s.sessions, int64(bearEnd))
	m := overlayMarket{e: s.e, first: first, dates: s.sessions[first:until], policy: pathPolicy{defense: &plan, window: 20}}
	if err := report.compare(m, "etf_only", bear.Tiers); err != nil {
		return HysteresisReport{}, err
	}
	m.first = -1
	m.dates = make([]int64, (end-start)/day)
	for i := range m.dates {
		m.dates[i] = start + int64(i)*day
	}
	for _, venue := range []string{"coinbase", "alpaca"} {
		m.c, m.policy.gate = s.venues[venue], s.gates[venue][28]
		control, err := plan.combined(s.e, m.c, "invvol")
		if err != nil {
			return HysteresisReport{}, err
		}
		if err := report.compare(m, venue, control.Tiers); err != nil {
			return HysteresisReport{}, err
		}
	}
	return report, nil
}
