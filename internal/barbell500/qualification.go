package barbell500

import (
	"slices"
	"time"

	"gelt/internal/money"
)

const (
	overlapStart  int64 = 1757548800 // 2025-09-11 UTC
	strictStart   int64 = 1782864000 // 2026-07-01 UTC
	decemberFirst int64 = 1796083200
)

type Qualification struct {
	Windows [2]Window `json:"windows"`
	Gates   Gates     `json:"strict_unseen_gates"`
}

type Window struct {
	Label        string              `json:"label"`
	Independent  bool                `json:"independent_oos"`
	Start        time.Time           `json:"start_utc"`
	End          time.Time           `json:"end_exclusive_utc"`
	CalendarDays int64               `json:"calendar_days"`
	ETFSessions  int                 `json:"etf_sessions"`
	Runs         [3]QualificationRun `json:"runs"`
}

// The qualification wire format always includes the latch and exit map,
// even for tiers with no breaches. Replay retains its sparse JSON format.
type QualificationRun struct {
	Stress    int64             `json:"stress"`
	Final     money.Decimal     `json:"final_equity"`
	Net       money.Decimal     `json:"net_return"`
	MaxDD     money.Decimal     `json:"max_dd"`
	Sides     [2]int            `json:"sides"`
	Switches  [2]int            `json:"switches"`
	Fees      [2]money.Decimal  `json:"fees_usd"`
	Hard      []string          `json:"hard"`
	Peak      []string          `json:"peak"`
	Dust      int               `json:"dust"`
	Halted    bool              `json:"halted"`
	Flattened map[string]string `json:"flattened"`
}

type Gates struct {
	PositiveNet2x bool `json:"positive_net_2x"`
	NoTrips       bool `json:"zero_breaker_trips_all_tiers"`
	DrawdownOK    bool `json:"max_dd_under_15pct_all_tiers"`
	NoDust        bool `json:"zero_dust_all_tiers"`
	Passed        bool `json:"all_passed"`
}

func strictGates(runs [3]QualificationRun) Gates {
	g := Gates{PositiveNet2x: runs[1].Net.Sign() > 0, NoTrips: true, DrawdownOK: true, NoDust: true}
	for _, r := range runs {
		g.NoTrips = g.NoTrips && !r.Halted && len(r.Hard) == 0 && len(r.Peak) == 0
		g.DrawdownOK = g.DrawdownOK && r.MaxDD.Cmp(money.MustParse("0.15")) < 0
		g.NoDust = g.NoDust && r.Dust == 0
	}
	g.Passed = g.PositiveNet2x && g.NoTrips && g.DrawdownOK && g.NoDust
	return g
}

func validDates(ts []int64, daily bool) bool {
	for i, t := range ts {
		// Keep the final exclusive UTC timestamp representable in JSON.
		if t <= 0 || t >= 253402214400 || t%day != 0 || i > 0 && (t <= ts[i-1] || daily && t-ts[i-1] != day) {
			return false
		}
	}
	return len(ts) > 0
}

// Qualify uses the named temporal split only. The label is not an
// attestation that the supplied observations have never been inspected.
func Qualify(etf, crypto Tape) (Qualification, error) {
	return qualify(etf, crypto, qualifyWindow)
}

// QualifyConjunction fixes the 120d ETF plan, signed-variance and VolCap
// crypto filters and bounded inverse-volatility allocation for both windows.
func QualifyConjunction(etf, crypto Tape) (Qualification, error) {
	return qualify(etf, crypto, qualifyConjunctionWindow)
}

type windowReplay func(string, bool, panel, panel, int64, int64, []int64) (Window, error)

func qualify(etf, crypto Tape, replayWindow windowReplay) (Qualification, error) {
	for _, source := range []string{etf.Source, crypto.Source} {
		if source != "coinbase" && source != "alpaca" && source != "synthetic" {
			return Qualification{}, errInvalid
		}
	}
	dates, days := etf.Sessions, crypto.Sessions
	if !validDates(dates, false) || !validDates(days, true) {
		return Qualification{}, errInvalid
	}
	warm, _ := slices.BinarySearch(dates, time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC).Unix())
	if warm == len(dates) || time.Unix(dates[warm], 0).UTC().Year() != 2020 {
		return Qualification{}, errInvalid
	}
	first, _ := slices.BinarySearch(dates, overlapStart)
	split, _ := slices.BinarySearch(dates, strictStart)
	last := dates[len(dates)-1]
	if first < 121 || split == first || split == len(dates) ||
		(last < decemberFirst && len(dates)-split < 100) ||
		days[0] > overlapStart-56*day || days[len(days)-1] < last || days[len(days)-1] < strictStart+149*day {
		return Qualification{}, errInvalid
	}
	e, err := parseRows(etf, false)
	if err != nil {
		return Qualification{}, err
	}
	c, err := parseRows(crypto, true)
	if err != nil {
		return Qualification{}, err
	}
	var q Qualification
	q.Windows[0], err = replayWindow("RETROSPECTIVE_OVERLAP", false, e, c, overlapStart, strictStart, dates[first:split])
	if err != nil {
		return Qualification{}, err
	}
	q.Windows[1], err = replayWindow("STRICT_UNSEEN_HOLDOUT", true, e, c, strictStart, last+day, dates[split:])
	if err != nil {
		return Qualification{}, err
	}
	q.Gates = strictGates(q.Windows[1].Runs)
	return q, nil
}

func qualifyWindow(label string, independent bool, e, c panel, from, until int64, sessions []int64) (Window, error) {
	w := Window{Label: label, Independent: independent, Start: time.Unix(from, 0).UTC(), End: time.Unix(until, 0).UTC(),
		CalendarDays: (until - from) / day, ETFSessions: len(sessions)}
	initial := money.Int(500)
	for i := range w.Runs {
		stress := int64(i + 1)
		// Keep full indices for signal history and phase, but never step a
		// warm-up bar. Start peak tracking before the first eligible entry fee.
		left, right := book(e, stress), book(c, stress)
		left.lastOpen, right.lastOpen = sessions[len(sessions)-1], until-day
		a := audit{high: initial, Run: Run{Hard: []string{}, Peak: []string{}, Flattened: map[string]string{}}}
		for ts := from; ts < until; ts += day {
			if err := a.advance(ts, left, right, EnforceBreaker); err != nil {
				return Window{}, err
			}
		}
		r := QualificationRun{Stress: stress, Final: a.Final, Net: a.Final.Quo(initial).Sub(one), MaxDD: a.MaxDD,
			Hard: a.Hard, Peak: a.Peak, Halted: a.Halted, Flattened: a.Flattened, Dust: a.Dust}
		for j, b := range []*sleeve{left, right} {
			if b.held != "" || !b.units.IsZero() || b.mark != b.cash || b.sides%2 != 0 {
				return Window{}, errInvalid
			}
			r.Sides[j], r.Switches[j], r.Fees[j] = b.sides, b.switches, b.fees
		}
		if !r.Net.Valid() || r.Final != money.Int(50).Add(left.cash).Add(right.cash) {
			return Window{}, errInvalid
		}
		w.Runs[i] = r
	}
	return w, nil
}

func qualifyConjunctionWindow(label string, independent bool, e, c panel, from, until int64, sessions []int64) (Window, error) {
	w := Window{Label: label, Independent: independent, Start: time.Unix(from, 0).UTC(), End: time.Unix(until, 0).UTC(),
		CalendarDays: (until - from) / day, ETFSessions: len(sessions)}
	lastETF := sessions[len(sessions)-1]
	for i := range w.Runs {
		b := newConjunction(e, c, int64(i+1), true)
		// Reset the target, capital, high and control marks at each
		// boundary. Keep the original 2021 ETF phase and prior closes.
		var target string
		for ts := from; ts < until; ts += day {
			j, session := e.index[ts]
			if !session {
				j = -1
			} else if ts == lastETF {
				target = ""
			} else {
				target = e.choose(j, target)
			}
			if err := b.advance(ts, [2]int{j, c.index[ts]}, target, true, ts == until-day); err != nil {
				return Window{}, err
			}
		}
		a := b.audit
		r := QualificationRun{Stress: a.Stress, Final: a.Final, Net: a.Final.Quo(money.Int(500)).Sub(one), MaxDD: a.MaxDD,
			Hard: a.Hard, Peak: a.Peak, Halted: a.Halted, Flattened: a.Flattened, Dust: a.Dust}
		// InvVol may trim or add without a switch. Require flat, fully
		// reconciled cash rather than assuming an even number of sides.
		for k, sleeve := range b.books {
			if sleeve.held != "" || !sleeve.units.IsZero() || sleeve.mark != sleeve.cash {
				return Window{}, errInvalid
			}
			r.Sides[k], r.Switches[k], r.Fees[k] = sleeve.sides, sleeve.switches, sleeve.fees
		}
		if !r.Net.Valid() || r.Final != money.Int(50).Add(b.books[0].cash).Add(b.books[1].cash) {
			return Window{}, errInvalid
		}
		w.Runs[i] = r
	}
	return w, nil
}
