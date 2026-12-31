//go:build legacy_batches

package barbell500

import (
	"math/big"
	"slices"
	"strings"
	"time"

	"gelt/internal/money"
)

const (
	vetoCash     = "control_cash_0pct"
	vetoGold     = "veto_gld_only"
	vetoDollar   = "veto_uup_only"
	vetoMomentum = "veto_gld_uup_mom60"
)

var vetoRules = [...]string{vetoCash, vetoGold, vetoDollar, vetoMomentum}

type VetoCrisisReport struct {
	Schema         string            `json:"schema"`
	Status         string            `json:"status"`
	Route          string            `json:"route"`
	Locked         bool              `json:"tier3_locked"`
	Holdout        bool              `json:"holdout_materialized"`
	Synthetic      bool              `json:"synthetic"`
	Width          int               `json:"batch_width"`
	Allocator      string            `json:"allocator"`
	EnforceBreaker bool              `json:"enforce_breaker"`
	Tapes          map[string]string `json:"tape_sha256"`
	CumulativeDSR  *string           `json:"cumulative_dsr"`
	Rows           []vetoRow         `json:"rows"`
}

type vetoRow struct {
	Window         string                       `json:"window"`
	Venue          string                       `json:"venue"`
	First          string                       `json:"first_utc"`
	Last           string                       `json:"last_utc"`
	Stress         int64                        `json:"stress"`
	ID             string                       `json:"id"`
	Bars           int                          `json:"observations"`
	Vetoes         int                          `json:"veto_decisions"`
	Gold           int                          `json:"veto_opens_held_gld"`
	Dollar         int                          `json:"veto_opens_held_uup"`
	Switches       int                          `json:"etf_symbol_switches"`
	Sides          [2]int                       `json:"etf_crypto_sides"`
	Trips          int                          `json:"breaker_trips"`
	Metrics        map[string]money.WireDecimal `json:"metrics"`
	Exact          map[string][2]string         `json:"exact"`
	UnderwaterDays int                          `json:"control_drawdown_days"`
	Correlation    *string                      `json:"drawdown_pearson_on_control_drawdown_days"`
	BelowLimit     bool                         `json:"drawdown_pearson_below_035"`
	LocalDSR       *string                      `json:"batch_local_dsr"`
}

// k is the current open in the crisis calendar. The 60 returns end at
// yesterday's close. Strict improvement leaves GLD first on positive ties.
func vetoTarget(rule string, plan *defensePlan, j int, crisis panel, k int) (string, error) {
	if !plan.days[j].veto {
		return plan.symbols[j], nil
	}
	switch rule {
	case vetoCash:
		return "", nil
	case vetoGold:
		return "GLD", nil
	case vetoDollar:
		return "UUP", nil
	case vetoMomentum:
		if k < 61 {
			return "", errInvalid
		}
		best, target := one, ""
		for _, name := range []string{"GLD", "UUP"} {
			rows := crisis.rows[name]
			if k >= len(rows) || rows[k-61].close.Sign() <= 0 || rows[k-1].close.Sign() <= 0 {
				return "", errInvalid
			}
			ratio := rows[k-1].close.Quo(rows[k-61].close)
			if ratio.Cmp(best) > 0 {
				best, target = ratio, name
			}
		}
		return target, nil
	default:
		return "", errInvalid
	}
}

type vetoFees struct {
	entry, exit, switchEntry, switchExit money.Decimal
	switches                             int
}

// Count actual fills after the breaker and minimum-size checks. A role
// change from defensive GLD to core GLD does not trade the same security.
func (f *vetoFees) record(j int, before, after *sleeve) error {
	if j < 0 || before.held == after.held {
		if before.fees != after.fees || before.units != after.units || before.held != after.held {
			return errInvalid
		}
		return nil
	}
	sold := before.value(j).Sub(before.cash).Mul(before.sell)
	bought := after.value(j).Sub(after.cash).Mul(after.buy)
	if after.fees.Sub(before.fees) != sold.Add(bought) {
		return errInvalid
	}
	f.entry, f.exit = f.entry.Add(bought), f.exit.Add(sold)
	if before.held != "" && after.held != "" {
		f.switches++
		f.switchEntry, f.switchExit = f.switchEntry.Add(bought), f.switchExit.Add(sold)
	}
	return nil
}

func (r *vetoRow) replay(m overlayMarket) (crisisSeriesStats, vetoFees, error) {
	var fees vetoFees
	books := invPair(m.e, m.c, r.Stress)
	a := audit{high: money.Int(500), Run: Run{Stress: r.Stress}}
	marks := make([]money.Decimal, 0, len(m.dates))
	for n, ts := range m.dates {
		if ts >= end || ts%day != 0 || n > 0 && ts <= m.dates[n-1] {
			return crisisSeriesStats{}, fees, errCutoff
		}
		j, i := m.first+n, -1
		if m.first < 0 {
			var session bool
			if j, session = m.e.index[ts]; !session {
				j = -1
			}
			if i, session = m.c.index[ts]; !session || i != n {
				return crisisSeriesStats{}, fees, errInvalid
			}
		}
		var targets [2]string
		veto := false
		if !a.Halted && n < len(m.dates)-1 {
			if j >= 0 {
				k, ok := m.d.index[ts]
				if !ok {
					return crisisSeriesStats{}, fees, errInvalid
				}
				veto = m.policy.defense.days[j].veto
				var err error
				targets[0], err = vetoTarget(r.ID, m.policy.defense, j, m.d, k)
				if err != nil {
					return crisisSeriesStats{}, fees, err
				}
			}
			if i >= 0 {
				targets[1] = m.policy.choose(m.c, i, books[1].held)
			}
		}
		before := *books[0]
		// Batch 42's fixed $225 books preview costs and flatten through
		// opening gaps. The last bear open also receives empty targets.
		if err := compressionOpen(books, &a, ts, [2]int{j, i}, targets); err != nil {
			return crisisSeriesStats{}, fees, err
		}
		if err := fees.record(j, &before, books[0]); err != nil {
			return crisisSeriesStats{}, fees, err
		}
		if veto {
			r.Vetoes++
			switch books[0].held {
			case "GLD":
				r.Gold++
			case "UUP":
				r.Dollar++
			}
		}
		marks = append(marks, a.Final)
	}
	for i, b := range books {
		if b.held != "" || !b.units.IsZero() || b.cash != b.mark || b.sides%2 != 0 {
			return crisisSeriesStats{}, fees, errInvalid
		}
		a.Fees[i], a.Sides[i] = b.fees, b.sides
	}
	if fees.entry.Add(fees.exit) != a.Fees[0] {
		return crisisSeriesStats{}, fees, errInvalid
	}
	r.Sides, r.Switches = a.Sides, fees.switches
	if a.Halted {
		r.Trips = 1
	}
	return crisisStats(marks, a.Run), fees, nil
}

func (r *vetoRow) display(s, control crisisAccount, f vetoFees) error {
	values := overlayValues{
		"final_usd": s.Final, "net_pct": s.Net.Mul(money.Int(100)),
		"max_dd_pct":   s.MaxDD.Mul(money.Int(100)),
		"delta_net_pp": s.Net.Sub(control.Net).Mul(money.Int(100)),
		"delta_dd_pp":  s.MaxDD.Sub(control.MaxDD).Mul(money.Int(100)),
		"fees_usd":     s.Fees, "crypto_fees_usd": s.Fees.Sub(f.entry).Sub(f.exit),
		"etf_entry_fees_usd": f.entry, "etf_exit_fees_usd": f.exit,
		"switch_entry_fees_usd": f.switchEntry, "switch_exit_fees_usd": f.switchExit,
	}
	r.Metrics = make(map[string]money.WireDecimal, len(values))
	r.Exact = make(map[string][2]string, len(values))
	for key, value := range values {
		wire, err := money.NewWireDecimal(value, 12)
		q, ok := new(big.Rat).SetString(value.String())
		if err != nil || !ok {
			return errInvalid
		}
		r.Metrics[key] = wire
		r.Exact[key] = [2]string{q.Num().String(), q.Denom().String()}
	}
	return nil
}

func (report *VetoCrisisReport) compare(m overlayMarket, venue string) error {
	window := "trainval"
	if m.first >= 0 {
		window = "bear_2022"
	}
	date := func(ts int64) string { return time.Unix(ts, 0).UTC().Format(time.DateOnly) }
	for tier := int64(1); tier <= 3; tier++ {
		var control crisisSeriesStats
		var underwater []int
		var moments [4]*crisisMoments
		var rows [4]vetoRow
		for i, id := range vetoRules {
			r := &rows[i]
			*r = vetoRow{Window: window, Venue: venue, Stress: tier, ID: id, Bars: len(m.dates),
				First: date(m.dates[0]), Last: date(m.dates[len(m.dates)-1])}
			path, fees, err := r.replay(m)
			if err != nil {
				return err
			}
			if i == 0 {
				control, underwater = path, belowPeak(path.marks)
			}
			if err := r.display(path.account, control.account, fees); err != nil {
				return err
			}
			r.UnderwaterDays = len(underwater)
			r.Correlation, r.BelowLimit = washoutPearson(selectDays(control.depth, underwater), selectDays(path.depth, underwater))
			moments[i] = crisisMoment(path.returns)
		}
		for i, dsr := range compressionDSR(moments, len(m.dates)) {
			rows[i].LocalDSR = dsr
		}
		report.Rows = append(report.Rows, rows[:]...)
	}
	return nil
}

// VetoCrisisOverlay uses the pinned, isolated Batch 37 input contract.
// Rank the original six ETFs first. GLD always executes on its existing
// macro open. Align UUP by date, never by offsets across distinct calendars.
func VetoCrisisOverlay(path, etf, cb, ap string) (VetoCrisisReport, error) {
	for _, name := range []string{path, etf, cb, ap} {
		if strings.Contains(strings.ToUpper(name), "SEALED-HOLDOUT") {
			return VetoCrisisReport{}, errStage
		}
	}
	s, d, pins, synthetic, err := crisisInputs(path, etf, cb, ap)
	if err != nil {
		return VetoCrisisReport{}, err
	}
	first, _ := slices.BinarySearch(s.sessions, int64(bearStart))
	until, _ := slices.BinarySearch(s.sessions, int64(bearEnd))
	if first < 200 || until <= first+1 {
		return VetoCrisisReport{}, errInvalid
	}
	plan := planDefense(s.e, s.sessions, cappedCore)
	uup := make([]bar, len(s.sessions))
	for j, ts := range s.sessions {
		if ts >= end {
			return VetoCrisisReport{}, errCutoff
		}
		if ts >= bearStart && ts < bearEnd || ts >= start {
			k, ok := d.index[ts]
			if !ok || k < 61 {
				return VetoCrisisReport{}, errInvalid
			}
			uup[j] = d.rows["UUP"][k]
		}
	}
	s.e.rows["UUP"] = uup
	r := VetoCrisisReport{Schema: "gelt.batch43.veto-crisis-overlay.v1", Status: "NOT_QUALIFIED", Route: Route, Locked: true,
		Synthetic: synthetic, Width: len(vetoRules), Allocator: "fixed_25bp", EnforceBreaker: true, Tapes: pins}
	m := overlayMarket{e: s.e, d: d, first: first, dates: s.sessions[first:until], policy: pathPolicy{defense: &plan, window: 20}}
	if err := r.compare(m, "etf_only"); err != nil {
		return VetoCrisisReport{}, err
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
			return VetoCrisisReport{}, err
		}
	}
	return r, nil
}
