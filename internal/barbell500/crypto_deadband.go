//go:build legacy_batches

package barbell500

import (
	"errors"
	"slices"
	"time"

	"gelt/internal/money"
)

type turnoverRule string

const (
	turnoverControl turnoverRule = "control_capped_core"
	holdFive        turnoverRule = "min_hold_5d"
	holdTen         turnoverRule = "min_hold_10d"
	quarterBand     turnoverRule = "deadband_25pct"
)

var ErrTurnoverParity = errors.New("crypto turnover control differs from frozen capped core")

type CryptoDeadbandReport struct {
	Schema         string            `json:"schema"`
	Status         string            `json:"status"`
	Route          string            `json:"route"`
	Locked         bool              `json:"tier3_locked"`
	Holdout        bool              `json:"holdout_materialized"`
	Synthetic      bool              `json:"synthetic"`
	EnforceBreaker bool              `json:"enforce_breaker"`
	Width          int               `json:"batch_width"`
	Tapes          map[string]string `json:"tape_sha256"`
	Rules          []turnoverRule    `json:"rules"`
	BearCrypto     string            `json:"crypto_2022"`
	Bear           []turnoverRow     `json:"etf_only_2022"`
	Rows           []turnoverRow     `json:"trainval"`
	Concordance    []efficiencyPair  `json:"venue_concordance"`
}

type turnoverRow struct {
	Venue   string          `json:"venue"`
	Stress  int64           `json:"stress"`
	ID      turnoverRule    `json:"id"`
	Bars    int             `json:"observations"`
	Blocked int             `json:"deferred_voluntary_trades"`
	Metrics turnoverMetrics `json:"metrics"`
	Delta   turnoverMetrics `json:"delta_vs_control"`
}

// As in Batch 48, preserve exact ratios as strings, including quotients
// longer than a journal Decimal. Round only the Markdown rendering.
type turnoverMetrics struct {
	Net       string  `json:"net_pct"`
	DD        string  `json:"max_dd_pct"`
	Calmar    *string `json:"calmar"`
	Switches  int     `json:"crypto_switches"`
	Rotations int     `json:"coin_to_coin"`
	Resizes   int     `json:"crypto_resizes"`
	Sides     int     `json:"crypto_sides"`
	Fees      string  `json:"crypto_fees_usd"`
	TotalFees string  `json:"total_fees_usd"`
	Trips     int     `json:"breaker_trips"`
}

type turnoverAccount struct {
	switchRun
	acquired         int64 // UTC seconds at actual acquisition, unaffected by adds
	resizes, blocked int
}

func (a turnoverAccount) difference(b turnoverAccount) turnoverMetrics {
	d := rankDifference(a.switchRun, b.switchRun)
	x, y := a.lead[1], b.lead[1]
	return turnoverMetrics{Net: d.Net, DD: d.DD, Calmar: d.Calmar,
		Switches: x.switches - y.switches, Rotations: a.rotations - b.rotations,
		Resizes: a.resizes - b.resizes, Sides: x.sides - y.sides,
		Fees: x.fees.Sub(y.fees).String(), TotalFees: d.TotalFees, Trips: d.Trips}
}

// At one open both weights have the same price and equity denominator.
// A replacement removes the whole incumbent weight. Empty targets are
// defensive exits and entries from cash have no incumbent to protect.
func (r turnoverRule) deferTrade(age int64, old, next *sleeve, target string) bool {
	if old.held == "" || target == "" || old.held == next.held && old.units == next.units {
		return false
	}
	switch r {
	case turnoverControl:
		return false
	case holdFive:
		return age < 5*day
	case holdTen:
		return age < 10*day
	case quarterBand:
		return next.held == old.held && next.units.Sub(old.units).Abs().Mul(money.Int(4)).Cmp(old.units) < 0
	default:
		return false
	}
}

// Project the actual funded trade, never a desired limit in isolation.
// On deferral rerun both sleeves from their pre-trade state. A temporary
// crypto band covers every possible reduction or add at this open while
// leaving the ETF, free-cash transfers and subsequent bands unchanged.
func (a *turnoverAccount) projectSpot(r turnoverRule, ts int64, index [2]int, targets [2]string, resize bool) (invBooks, bool, error) {
	left, right := *a.lead[0], *a.lead[1]
	books := invBooks{&left, &right}
	if err := books.execute(index, targets, a.limits, resize); err != nil {
		return invBooks{}, false, err
	}
	if !r.deferTrade(ts-a.acquired, a.lead[1], &right, targets[1]) {
		return books, false, nil
	}
	left, right = *a.lead[0], *a.lead[1]
	targets[1] = right.held
	right.band = right.value(index[1]).Add(a.limits[1])
	err := books.execute(index, targets, a.limits, resize)
	right.band = a.lead[1].band
	if err != nil || right.held != a.lead[1].held || right.units != a.lead[1].units || right.fees != a.lead[1].fees {
		return invBooks{}, false, errInvalid
	}
	return books, true, nil
}

func (a *turnoverAccount) spotOpen(m overlayMarket, i int, r turnoverRule) error {
	ts := m.dates[i]
	j, session := m.e.index[ts]
	if !session {
		j = -1
	}
	index := [2]int{j, i}
	before := a.lead.equity(index)
	old := *a.lead[1]
	fees := a.lead[0].fees.Add(old.fees)
	breach := func(v money.Decimal) bool {
		return v.Cmp(money.Int(425)) <= 0 || v.Cmp(a.audit.high.Mul(money.MustParse("0.85"))) <= 0
	}
	latched := a.audit.Halted
	a.audit.Halted = latched || breach(before)
	terminal := i == len(m.dates)-1
	if !terminal && !a.audit.Halted {
		var targets [2]string
		if session {
			targets[0] = m.policy.defense.symbols[j]
		}
		targets[1] = m.policy.choose(m.c, i, old.held)
		atHigh := a.audit.Final == a.audit.high && before.Cmp(a.audit.high) >= 0
		resize, err := a.ctrl.step(index, targets[0], atHigh, m.policy)
		if err != nil {
			return err
		}
		if resize {
			a.limits = a.ctrl.limits
		}
		next, deferred, err := a.projectSpot(r, ts, index, targets, resize)
		if err != nil {
			return err
		}
		if breach(next.equity(index)) {
			a.audit.Halted = true
		} else {
			a.lead = next
			if deferred {
				a.blocked++
			}
		}
	}
	if terminal || a.audit.Halted {
		held := [2]string{a.lead[0].held, old.held}
		if err := a.lead.execute(index, [2]string{}, a.limits, false); err != nil {
			return err
		}
		// The frozen control's Flattened map records exits after a
		// prior latch, e.g. an ETF reopening after a weekend breach.
		for k, b := range a.lead {
			if latched && held[k] != "" && b.held == "" {
				if a.audit.Flattened == nil {
					a.audit.Flattened = make(map[string]string)
				}
				a.audit.Flattened[held[k]] = time.Unix(ts, 0).UTC().Format(time.DateOnly)
			}
		}
	}
	left, right := a.lead[0], a.lead[1]
	after := a.lead.equity(index)
	if after.Add(left.fees.Add(right.fees).Sub(fees)) != before || left.cash.Sign() < 0 || right.cash.Sign() < 0 ||
		a.limits[0].Cmp(capUSD) > 0 || a.limits[0].Add(a.limits[1]).Cmp(money.Int(450)) > 0 {
		return errInvalid
	}
	if right.held != "" && old.held != right.held {
		a.acquired = ts
		if old.held != "" {
			a.rotations++
		}
	} else if right.held != "" && right.units != old.units {
		a.resizes++
	}
	if err := a.audit.record(ts, after); err != nil {
		return err
	}
	a.audit.Halted = a.audit.Halted || a.audit.hard || a.audit.peak
	return nil
}

func newTurnover(m overlayMarket, stress int64) turnoverAccount {
	a := turnoverAccount{switchRun: switchRun{overlayAccount: newOverlay(m, overlayAllocations[0], stress), defined: true}}
	a.audit.Stress = stress
	return a
}

func (r turnoverRule) replaySpot(m overlayMarket, stress int64) (turnoverAccount, error) {
	a := newTurnover(m, stress)
	for i := range m.dates {
		if err := a.spotOpen(m, i, r); err != nil {
			return turnoverAccount{}, err
		}
	}
	for _, b := range a.lead {
		if b.held != "" || !b.units.IsZero() || b.mark != b.cash {
			return turnoverAccount{}, errInvalid
		}
	}
	if b := a.lead[1]; b.sides != b.switches+a.rotations+a.resizes {
		return turnoverAccount{}, errInvalid
	}
	a.calmar, a.defined = overlayCalmar(a.audit.Final, a.audit.MaxDD, int64(len(m.dates)))
	return a, nil
}

// CryptoDeadbandScreen admits only the three calendar-first Batch 39
// exports or their pinned synthetic counterparts. No catalog discovery.
func CryptoDeadbandScreen(etf, cb, ap string) (CryptoDeadbandReport, error) {
	tapes, pins, err := readSwitchInputs([3]string{etf, cb, ap})
	if err != nil {
		return CryptoDeadbandReport{}, err
	}
	return turnoverScreen(tapes, pins)
}

func turnoverScreen(tapes [3]Tape, pins map[string]string) (CryptoDeadbandReport, error) {
	var zero CryptoDeadbandReport
	for _, t := range tapes {
		for _, ts := range t.Sessions {
			if ts >= end {
				return zero, errCutoff
			}
		}
	}
	var panels [3]panel
	for k, t := range tapes {
		p, err := parse(t, k != 0)
		if err != nil {
			return zero, err
		}
		p.volCap = k != 0
		panels[k] = p
	}
	r := CryptoDeadbandReport{Schema: "gelt.batch49.crypto-deadband.v1", Status: "NOT_QUALIFIED", Route: Route, Locked: true,
		Synthetic: tapes[0].Source == "synthetic", EnforceBreaker: true, Width: 4, Tapes: pins,
		Rules: []turnoverRule{turnoverControl, holdFive, holdTen, quarterBand}, BearCrypto: "UNAVAILABLE"}
	e, sessions := panels[0], tapes[0].Sessions
	plan := planDefense(e, sessions, cappedCore)
	bear, err := plan.bear(e, sessions)
	if err != nil {
		return zero, err
	}
	first, _ := slices.BinarySearch(sessions, int64(bearStart))
	until, _ := slices.BinarySearch(sessions, int64(bearEnd))
	m := overlayMarket{e: e, first: first, dates: sessions[first:until], policy: pathPolicy{defense: &plan, window: 20}}
	// An ETF-only reference is not a measurement of any crypto rule.
	for _, tier := range bear.Tiers {
		a, err := dailyBaseline.replay(m, sessions, tier.Stress)
		if err != nil {
			return zero, err
		}
		if !a.matches(tier.Run) {
			return zero, ErrTurnoverParity
		}
		initial := newTurnover(m, tier.Stress)
		initial.audit.Final = money.Int(500)
		ref := turnoverAccount{switchRun: a}
		ref.rotations = 0 // dailyBaseline counts ETF rotations
		r.Bear = append(r.Bear, turnoverRow{Venue: "etf_only", Stress: tier.Stress, ID: turnoverControl, Bars: len(m.dates),
			Metrics: ref.difference(initial), Delta: ref.difference(ref)})
	}
	var pairs EfficiencyReport
	for k, venue := range []string{"coinbase", "alpaca"} {
		m.first, m.dates, m.c = -1, tapes[k+1].Sessions, panels[k+1]
		m.policy.gate = btcSignedGate(m.c.rows["BTC/USD"])
		base, err := plan.combined(e, m.c, "invvol")
		if err != nil {
			return zero, err
		}
		for _, tier := range base.Tiers {
			initial := newTurnover(m, tier.Stress)
			initial.audit.Final = money.Int(500)
			var control turnoverAccount
			for _, rule := range r.Rules {
				a, err := rule.replaySpot(m, tier.Stress)
				if err != nil {
					return zero, err
				}
				if rule == turnoverControl {
					if !a.matches(tier.Run) {
						return zero, ErrTurnoverParity
					}
					control = a
				}
				delta := a.difference(control)
				r.Rows = append(r.Rows, turnoverRow{venue, tier.Stress, rule, len(m.dates), a.blocked, a.difference(initial), delta})
				if rule != turnoverControl {
					pairs.Rows = append(pairs.Rows, efficiencyRow{Venue: venue, Stress: tier.Stress, ID: string(rule), Delta: switchMetrics{Net: delta.Net, DD: delta.DD}})
				}
			}
		}
	}
	pairs.pairVenues()
	r.Concordance = pairs.Concordance
	return r, nil
}
