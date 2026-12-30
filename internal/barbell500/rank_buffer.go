//go:build legacy_batches

package barbell500

import (
	"errors"
	"slices"

	"gelt/internal/money"
)

type rankRule string

const (
	rankControl rankRule = "control_capped_core"
	holdTop2    rankRule = "hold_top2"
	holdTop3    rankRule = "hold_top3"
	consensus   rankRule = "consensus_60_120"
)

var ErrRankParity = errors.New("rank buffer control differs from frozen capped core")

type rankDay struct {
	order []string // positive 120-session scores, descending
	short string   // independent 60-session leader
}

// Parsed prices are positive. Both horizons share the last 20 completed
// returns. The historical lowVolScore uses 120, despite its strategy ID.
func lowVol60(rows []bar, i int) money.Decimal {
	if i <= 60 || i > len(rows) {
		return money.Decimal{}
	}
	gain := rows[i-1].close.Quo(rows[i-61].close).Sub(one)
	if gain.Sign() <= 0 {
		return money.Decimal{}
	}
	variance := annualVariance(rows, i).Quo(money.Int(252))
	if variance.Sign() <= 0 {
		return money.Decimal{}
	}
	return gain.Mul(gain).Quo(variance)
}

func rankOpen(e panel, i int) rankDay {
	var d rankDay
	var best money.Decimal
	scores := make(map[string]money.Decimal)
	for _, s := range funds {
		if s == "SPY" {
			continue
		}
		if v := lowVolScore(e.rows[s], i); v.Sign() > 0 {
			scores[s] = v
			d.order = append(d.order, s)
		}
		if v := lowVol60(e.rows[s], i); v.Cmp(best) > 0 {
			best, d.short = v, s
		}
	}
	// funds is alphabetical. Preserve that ordering on exact ties.
	slices.SortStableFunc(d.order, func(a, b string) int {
		return scores[b].Cmp(scores[a])
	})
	return d
}

func (d rankDay) target(rule rankRule, spy []bar, i int, held string) string {
	if len(d.order) == 0 {
		return ""
	}
	// Choose the actual candidate before applying SPY. A blocked
	// challenger cannot evict a defensive holding the rule would keep.
	target := d.order[0]
	if rule == consensus && target != d.short {
		target = held
	}
	if rule == holdTop2 || rule == holdTop3 {
		pos := slices.Index(d.order, held)
		if pos >= 0 && (pos < 2 || rule == holdTop3 && pos == 2) && !equityVeto(held, spy, i) {
			return held
		}
	}
	if equityVeto(target, spy, i) {
		return ""
	}
	return target
}

type RankBufferReport struct {
	Schema         string            `json:"schema"`
	Status         string            `json:"status"`
	Route          string            `json:"route"`
	Locked         bool              `json:"tier3_locked"`
	Holdout        bool              `json:"holdout_materialized"`
	Synthetic      bool              `json:"synthetic"`
	EnforceBreaker bool              `json:"enforce_breaker"`
	Width          int               `json:"batch_width"`
	Tapes          map[string]string `json:"tape_sha256"`
	Rules          []rankRule        `json:"rules"`
	Rows           []rankRow         `json:"rows"`
	Concordance    []efficiencyPair  `json:"venue_concordance"`
}

type rankRow struct {
	Window  string      `json:"window"`
	Venue   string      `json:"venue"`
	Stress  int64       `json:"stress"`
	ID      rankRule    `json:"id"`
	Bars    int         `json:"observations"`
	Metrics rankMetrics `json:"metrics"`
	Delta   rankMetrics `json:"delta_vs_control"`
}

type rankMetrics struct {
	switchMetrics
	TotalFees string `json:"total_fees_usd"`
}

func rankDifference(a, b switchRun) rankMetrics {
	fees := a.lead[0].fees.Add(a.lead[1].fees).Sub(b.lead[0].fees).Sub(b.lead[1].fees)
	return rankMetrics{a.minus(b), fees.String()}
}

func (r rankRule) replayRanks(m overlayMarket, ranks []rankDay, stress int64) (switchRun, error) {
	a := switchRun{overlayAccount: newOverlay(m, overlayAllocations[0], stress)}
	a.audit.Stress = stress
	// The sizing reference receives the same target as the traded account.
	// Only ranks are shared across accounts, never holdings or target paths.
	plan := defensePlan{variant: cappedCore, symbols: make([]string, len(ranks))}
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
		if j >= 0 && !a.audit.Halted && n+1 < len(m.dates) {
			plan.symbols[j] = ranks[j].target(r, m.e.rows["SPY"], j, held)
		}
		if err := weeklyOpen(a.overlayAccount, m, n, j, i); err != nil {
			return switchRun{}, err
		}
		if next := a.lead[0].held; held != "" && next != "" && next != held {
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

func (report *RankBufferReport) compare(m overlayMarket, ranks []rankDay, venue string, tiers [3]defenseTier) error {
	window := "trainval"
	if m.first >= 0 {
		window = "bear_2022"
	}
	for _, tier := range tiers {
		initial := switchRun{overlayAccount: newOverlay(m, overlayAllocations[0], tier.Stress), defined: true}
		initial.audit.Final = money.Int(500)
		var control switchRun
		for _, rule := range report.Rules {
			a, err := rule.replayRanks(m, ranks, tier.Stress)
			if err != nil {
				return err
			}
			if rule == rankControl {
				if !a.matches(tier.Run) {
					return ErrRankParity
				}
				control = a
			}
			report.Rows = append(report.Rows, rankRow{window, venue, tier.Stress, rule, len(m.dates),
				rankDifference(a, initial), rankDifference(a, control)})
		}
	}
	return nil
}

// RankBufferScreen authenticates all three calendars before price access.
// Accept only the pinned Batch 39 files or the pinned synthetic fixture.
func RankBufferScreen(etf, cb, ap string) (RankBufferReport, error) {
	tapes, pins, err := readSwitchInputs([3]string{etf, cb, ap})
	if err != nil {
		return RankBufferReport{}, err
	}
	return rankScreen(tapes, pins)
}

func rankScreen(tapes [3]Tape, pins map[string]string) (RankBufferReport, error) {
	for _, tape := range tapes {
		for _, ts := range tape.Sessions {
			if ts >= end {
				return RankBufferReport{}, errCutoff
			}
		}
	}
	var panels [3]panel
	for k, t := range tapes {
		p, err := parse(t, k != 0)
		if err != nil {
			return RankBufferReport{}, err
		}
		p.volCap = k != 0
		panels[k] = p
	}
	rules := []rankRule{rankControl, holdTop2, holdTop3, consensus}
	report := RankBufferReport{Schema: "gelt.batch48.rank-buffer.v1", Status: "NOT_QUALIFIED", Route: Route, Locked: true,
		Synthetic: tapes[0].Source == "synthetic", EnforceBreaker: true, Width: len(rules), Rules: rules, Tapes: pins}
	e, sessions := panels[0], tapes[0].Sessions
	plan := planDefense(e, sessions, cappedCore)
	ranks := make([]rankDay, len(sessions))
	for i, ts := range sessions {
		if ts >= bearStart && ts < bearEnd || ts >= start {
			ranks[i] = rankOpen(e, i)
			if ranks[i].target(rankControl, e.rows["SPY"], i, "") != plan.symbols[i] {
				return RankBufferReport{}, ErrRankParity
			}
		}
	}
	bear, err := plan.bear(e, sessions)
	if err != nil {
		return RankBufferReport{}, err
	}
	first, _ := slices.BinarySearch(sessions, int64(bearStart))
	until, _ := slices.BinarySearch(sessions, int64(bearEnd))
	m := overlayMarket{e: e, first: first, dates: sessions[first:until], policy: pathPolicy{defense: &plan, window: 20}}
	if err := report.compare(m, ranks, "etf_only", bear.Tiers); err != nil {
		return RankBufferReport{}, err
	}
	var pairs EfficiencyReport
	for k, venue := range []string{"coinbase", "alpaca"} {
		m.first, m.dates, m.c = -1, tapes[k+1].Sessions, panels[k+1]
		m.policy.gate = btcSignedGate(m.c.rows["BTC/USD"])
		baseline, err := plan.combined(e, m.c, "invvol")
		if err != nil {
			return RankBufferReport{}, err
		}
		offset := len(report.Rows)
		if err := report.compare(m, ranks, venue, baseline.Tiers); err != nil {
			return RankBufferReport{}, err
		}
		for _, row := range report.Rows[offset:] {
			if row.ID != rankControl {
				pairs.Rows = append(pairs.Rows, efficiencyRow{Venue: venue, Stress: row.Stress, ID: string(row.ID), Delta: row.Delta.switchMetrics})
			}
		}
	}
	pairs.pairVenues()
	report.Concordance = pairs.Concordance
	return report, nil
}
