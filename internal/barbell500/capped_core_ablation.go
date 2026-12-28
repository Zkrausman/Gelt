package barbell500

import (
	"slices"
	"time"

	"gelt/internal/money"
)

type coreAxes struct {
	LowVol int `json:"lowvol_sessions"`
	SMA    int `json:"spy_sessions"`
	Signed int `json:"btc_returns"`
}

type coreCell struct {
	coreAxes
	defenseCase
}

// CoreAblation is a fixed descriptive comparison, with no winner selection.
type CoreAblation struct {
	Status         string            `json:"status"`
	Route          string            `json:"route"`
	Tier3Locked    bool              `json:"tier3_locked"`
	Synthetic      bool              `json:"synthetic"`
	Split          string            `json:"split"`
	EnforceBreaker bool              `json:"enforce_breaker"`
	Tapes          map[string]string `json:"tape_sha256"`
	Center         coreAxes          `json:"center"`
	Factors        []defenseCase     `json:"factors"`
	Grid           []coreCell        `json:"grid"`
	Passed         int               `json:"passed_neighbors_of_26"`
	Blends         []blendCase       `json:"exposure_matched"`
}

// Same daily LowVol score as lowVolScore. Only the gain horizon
// varies. The last 20 returns and ascending tie break stay fixed.
func coreWinner(e panel, i, h int) string {
	if h == 120 {
		return lowVolWinner(e, i)
	}
	if i <= h {
		return ""
	}
	var best money.Decimal
	winner := ""
	for _, s := range funds {
		if s == "SPY" {
			continue
		}
		rows := e.rows[s]
		gain := rows[i-1].close.Quo(rows[i-1-h].close).Sub(one)
		if gain.Sign() <= 0 {
			continue
		}
		v := annualVariance(rows, i)
		if v.Sign() <= 0 {
			continue
		}
		score := gain.Mul(gain).Quo(v)
		if score.Cmp(best) > 0 {
			best, winner = score, s
		}
	}
	return winner
}

func coreVeto(s string, spy []bar, i, n int) bool {
	if n == 200 {
		return equityVeto(s, spy, i)
	}
	if n == 0 || (s != "QQQ" && s != "SMH" && s != "XLE") {
		return false
	}
	if i < n {
		return true
	}
	var sum money.Decimal
	for _, r := range spy[i-n : i] {
		sum = sum.Add(r.close)
	}
	return spy[i-1].close.Mul(money.Int(int64(n))).Cmp(sum) <= 0
}

// Apply veto only after ranking. The variant controls only the
// manifestControl budget clamp, independently of this signal mask.
func corePlan(winners []string, spy []bar, n int, capETF bool) defensePlan {
	plan := defensePlan{lowVolControl, slices.Clone(winners), make([]defenseDay, len(winners))}
	if capETF {
		plan.variant = cappedCore
	}
	for i, s := range winners {
		if coreVeto(s, spy, i, n) {
			plan.symbols[i] = ""
			plan.days[i].veto = true
		}
	}
	return plan
}

type coreStudy struct {
	e        panel
	sessions []int64
	venues   map[string]panel
	gates    map[string]map[int][]bool
}

func loadCore(etf, cb, ap string) (coreStudy, map[string]string, bool, error) {
	var study coreStudy
	if err := defensePaths(etf, cb, ap); err != nil {
		return study, nil, false, err
	}
	t, hash, err := stagedTape(etf, nil)
	if err != nil {
		return study, nil, false, err
	}
	synthetic := t.Source == "synthetic"
	if !synthetic && (t.Source != "macro" || hash != macroDigest) {
		return study, nil, false, errInvalid
	}
	study.e, err = parse(t, false)
	if err != nil {
		return study, nil, false, err
	}
	study.sessions = t.Sessions
	study.venues = make(map[string]panel)
	study.gates = make(map[string]map[int][]bool)
	pins := map[string]string{"macro": hash}
	for name, path := range map[string]string{"coinbase": cb, "alpaca": ap} {
		tape, h, err := stagedTape(path, nil)
		if err != nil {
			return study, nil, false, err
		}
		if !defenseInputs(t, tape, hash, h, name) {
			return study, nil, false, errInvalid
		}
		c, err := parse(tape, true)
		if err != nil {
			return study, nil, false, err
		}
		c.volCap = true
		study.venues[name], pins[name] = c, h
		study.gates[name] = make(map[int][]bool)
		for _, n := range []int{21, 28, 35} {
			study.gates[name][n] = signedWindowGate(c.rows["BTC/USD"], n)
		}
	}
	return study, pins, synthetic, nil
}

func coreGates(tiers [3]defenseTier) Gates {
	var checks [3]QualificationRun
	for k, t := range tiers {
		checks[k] = QualificationRun{Net: t.Net, MaxDD: t.MaxDD, Hard: t.Hard, Peak: t.Peak, Halted: t.Halted, Dust: t.Dust}
	}
	return strictGates(checks)
}

func (s coreStudy) compare(plan defensePlan, b bearStress, n int, label string) (defenseCase, error) {
	row := defenseCase{label, "invvol", b, make(map[string]defenseVenue), b.Passed}
	for name, c := range s.venues {
		var v defenseVenue
		p := pathPolicy{window: 20, gate: s.gates[name][n], defense: &plan}
		for k := range v.Tiers {
			t := &v.Tiers[k]
			p.exposure = &t.exposure
			_, run, err := p.path(s.e, c, plan.symbols, nil, "invvol", EnforceBreaker, int64(k+1))
			if err != nil {
				return defenseCase{}, err
			}
			t.finish(run)
		}
		v.Gates = coreGates(v.Tiers)
		row.Venues[name] = v
		row.Passed = row.Passed && v.Gates.Passed
	}
	return row, nil
}

// CappedCoreAblation accepts only #577's isolated three-tape exports.
// 2022 has neither crypto nor dynamic transfers. A budget-only change
// cannot alter that $225 standalone book.
func CappedCoreAblation(etf, cb, ap string) (CoreAblation, error) {
	s, pins, synthetic, err := loadCore(etf, cb, ap)
	if err != nil {
		return CoreAblation{}, err
	}
	r := CoreAblation{Status: "NOT_QUALIFIED", Route: Route, Tier3Locked: true, Synthetic: synthetic,
		Split: "trainval", EnforceBreaker: true, Tapes: pins, Center: coreAxes{120, 200, 28}}
	var center defensePlan
	var baseline []string
	for _, h := range []int{90, 120, 150} {
		winners := make([]string, len(s.sessions))
		for i, ts := range s.sessions {
			if ts >= bearStart && (ts < bearEnd || ts >= start) {
				winners[i] = coreWinner(s.e, i, h)
			}
		}
		if h == 120 {
			baseline = winners
		}
		for _, m := range []int{150, 200, 250} {
			plan := corePlan(winners, s.e.rows["SPY"], m, true)
			b, err := plan.bear(s.e, s.sessions)
			if err != nil {
				return CoreAblation{}, err
			}
			for _, n := range []int{21, 28, 35} {
				row, err := s.compare(plan, b, n, cappedCore)
				if err != nil {
					return CoreAblation{}, err
				}
				axes := coreAxes{h, m, n}
				r.Grid = append(r.Grid, coreCell{axes, row})
				if axes == r.Center {
					center = plan
				} else if row.Passed {
					r.Passed++
				}
			}
		}
	}
	for _, rule := range []struct {
		label  string
		sma    int
		capETF bool
	}{
		{lowVolControl, 0, false}, {"spy200_only", 200, false}, {"cap225_only", 0, true},
	} {
		plan := corePlan(baseline, s.e.rows["SPY"], rule.sma, rule.capETF)
		b, err := plan.bear(s.e, s.sessions)
		if err != nil {
			return CoreAblation{}, err
		}
		row, err := s.compare(plan, b, 28, rule.label)
		if err != nil {
			return CoreAblation{}, err
		}
		r.Factors = append(r.Factors, row)
	}
	for _, cell := range r.Grid {
		if cell.coreAxes == r.Center {
			r.Factors = append(r.Factors, cell.defenseCase)
		}
	}
	dips := make([]dipPlan, len(s.sessions))
	for i, ts := range s.sessions {
		if ts >= bearStart && (ts < bearEnd || ts >= start) && center.symbols[i] == "" {
			dips[i] = dipEntry(s.e, i)
		}
	}
	for _, enabled := range []bool{false, true} {
		blend, err := s.blend(center, dips, enabled)
		if err != nil {
			return CoreAblation{}, err
		}
		r.Blends = append(r.Blends, blend)
	}
	return r, nil
}

type blendStats struct {
	Entries  int           `json:"dip_entries"`
	Sessions int           `json:"dip_sessions"`
	Fees     money.Decimal `json:"dip_fees_usd"`
	MaxGross money.Decimal `json:"max_post_open_etf_usd"`
	Trims    int           `json:"ceiling_trims"`
	inDip    bool
}

type blendCase struct {
	defenseCase
	Stats map[string][3]blendStats `json:"attribution"`
}

// One physical ETF book. A returning core liquidates a dip first, even
// for the same ticker. A dip can use only residual ETF cash after normal
// sales and transfers. The equal-book sizing signal remains core-only.
func (x *blendStats) execute(books invBooks, index [2]int, targets [2]string, limits invLimits, resize, flat bool, d dipPlan) error {
	i, b := index[0], books[0]
	if i < 0 {
		return books.execute(index, targets, limits, resize)
	}
	before, fees := books.equity(index), b.fees.Add(books[1].fees)
	hadDip := x.inDip
	if hadDip {
		oldFees := b.fees
		if err := dipStep(b, i, d, false, flat || targets[0] != ""); err != nil {
			return err
		}
		x.Fees = x.Fees.Add(b.fees.Sub(oldFees))
		x.inDip = b.held != ""
		if !x.inDip {
			b.switches++
		}
	}
	band := b.band
	if x.inDip {
		// Keep the dip unresized while still allowing crypto resizing and
		// ordinary idle-cash transfers. Both buy and sell deltas fit this band.
		targets[0] = b.held
		b.band = b.mark.Add(capUSD)
	}
	err := books.execute(index, targets, limits, resize)
	b.band = band
	if err != nil {
		return err
	}
	if !hadDip && !flat && targets[0] == "" && d.symbol != "" {
		if d.budget.Cmp(limits[0]) > 0 {
			d.budget = limits[0]
		}
		oldFees := b.fees
		if err := dipStep(b, i, d, false, false); err != nil {
			return err
		}
		if b.held != "" {
			x.inDip = true
			x.Entries++
			x.Fees = x.Fees.Add(b.fees.Sub(oldFees))
			b.switches++
		}
	}
	// Unlike the frozen budget-only center, both matched arms trim
	// appreciation at the open, including during a sizing freeze.
	if excess := b.mark.Sub(b.cash).Sub(capUSD); excess.Sign() > 0 {
		if excess.Cmp(money.Int(10)) < 0 {
			excess = money.Int(10)
		}
		oldFees := b.fees
		if err := (&spyFund{sleeve: b}).sellGross(i, excess); err != nil {
			return err
		}
		if x.inDip {
			x.Fees = x.Fees.Add(b.fees.Sub(oldFees))
		}
		b.mark = b.value(i)
		x.Trims++
	}
	if x.inDip {
		x.Sessions++
	}
	gross := b.mark.Sub(b.cash)
	if gross.Cmp(x.MaxGross) > 0 {
		x.MaxGross = gross
	}
	delta := b.fees.Add(books[1].fees).Sub(fees)
	if gross.Sign() < 0 || gross.Cmp(capUSD) > 0 || b.cash.Sign() < 0 || delta.Sign() < 0 || books.equity(index).Add(delta) != before {
		return errInvalid
	}
	return nil
}

func (s coreStudy) blendTier(plan defensePlan, dips []dipPlan, name string, stress int64, t *defenseTier, x *blendStats) error {
	c := s.venues[name]
	bear := name == "2022"
	dates := s.sessions
	var policy pathPolicy
	if bear {
		first, _ := slices.BinarySearch(dates, int64(bearStart))
		until, _ := slices.BinarySearch(dates, int64(bearEnd))
		dates = dates[first:until]
		c = panel{spot: true}
	} else {
		dates = make([]int64, (end-start)/day)
		for i := range dates {
			dates[i] = start + int64(i)*day
		}
		policy = pathPolicy{window: 20, gate: s.gates[name][28], defense: &plan}
	}
	books := invPair(s.e, c, stress)
	ctrl := manifestControl{books: invPair(s.e, c, stress), limits: invLimits{capUSD, capUSD}}
	a := audit{high: money.Int(500), Run: Run{Stress: stress, Hard: []string{}, Peak: []string{}}}
	for k, ts := range dates {
		i, session := s.e.index[ts]
		j := -1
		if bear {
			i, session = slices.BinarySearch(s.sessions, ts)
		} else {
			j = c.index[ts]
		}
		if !session {
			i = -1
		}
		index := [2]int{i, j}
		flat := a.Halted || k == len(dates)-1
		old := [2]string{books[0].held, books[1].held}
		var targets [2]string
		var d dipPlan
		var resize bool
		if !flat {
			if session {
				targets[0] = plan.symbols[i]
				if dips != nil {
					d = dips[i]
				}
			}
			if !bear {
				targets[1] = policy.choose(c, j, old[1])
				high := a.Final == a.high && books.equity(index).Cmp(a.high) >= 0
				var err error
				resize, err = ctrl.step(index, targets[0], high, policy)
				if err != nil {
					return err
				}
			}
		}
		if err := x.execute(books, index, targets, ctrl.limits, resize, flat, d); err != nil {
			return err
		}
		if session {
			t.Sessions++
			if books[0].held != "" {
				t.Invested++
			} else if !flat {
				if plan.days[i].veto {
					t.VetoCash++
				} else if targets[0] != "" {
					t.Unfunded++
				}
			}
		}
		if a.Halted {
			for n, b := range books {
				if old[n] != "" && b.held == "" {
					if a.Flattened == nil {
						a.Flattened = make(map[string]string)
					}
					a.Flattened[old[n]] = time.Unix(ts, 0).UTC().Format(time.DateOnly)
				}
			}
		}
		if err := a.record(ts, books.equity(index)); err != nil {
			return err
		}
		a.Halted = a.Halted || a.hard || a.peak
	}
	for k, b := range books {
		if b.held != "" || !b.units.IsZero() || b.mark != b.cash {
			return errInvalid
		}
		a.Sides[k], a.Switches[k], a.Fees[k] = b.sides, b.switches, b.fees
	}
	t.finish(a.Run)
	return nil
}

func (s coreStudy) blend(plan defensePlan, dips []dipPlan, enabled bool) (blendCase, error) {
	row := blendCase{Stats: make(map[string][3]blendStats)}
	row.Variant, row.Allocator = "strict_core", "invvol"
	if enabled {
		row.Variant = "strict_core_plus_pullback"
	} else {
		dips = nil
	}
	row.Venues = make(map[string]defenseVenue)
	for _, name := range []string{"2022", "coinbase", "alpaca"} {
		var v defenseVenue
		var stats [3]blendStats
		for k := range stats {
			if err := s.blendTier(plan, dips, name, int64(k+1), &v.Tiers[k], &stats[k]); err != nil {
				return blendCase{}, err
			}
		}
		row.Stats[name] = stats
		if name == "2022" {
			row.Bear.Tiers = v.Tiers
			row.Bear.score()
			row.Passed = row.Bear.Passed
		} else {
			v.Gates = coreGates(v.Tiers)
			row.Venues[name] = v
			row.Passed = row.Passed && v.Gates.Passed
		}
	}
	return row, nil
}
