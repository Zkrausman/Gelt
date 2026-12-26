package barbell500

import (
	"slices"

	"gelt/internal/money"
)

// The common variance denominator cancels in invSplit. Never consult
// today's open mark when estimating dispersion of the equal-budget books.
func (p pathPolicy) variance(marks []money.Decimal) money.Decimal {
	if p.window == 20 {
		return invVariance(marks)
	}
	rows := marks[len(marks)-p.window-1:]
	var sum, squares money.Decimal
	for i, value := range rows[1:] {
		if value != rows[i] {
			r := value.Quo(rows[i]).Sub(one)
			sum = sum.Add(r)
			squares = squares.Add(r.Mul(r))
		}
	}
	return money.Int(int64(p.window)).Mul(squares).Sub(sum.Mul(sum))
}

type neighborhood struct {
	Lookback int `json:"lookback"`
	Cadence  int `json:"cadence"`
	Window   int `json:"invvol_window"`
}

// Preserve the original 2021 session anchor. Begin flat on the common
// window, rank completed closes only and retain the first symbol on ties.
func (n neighborhood) plan(e panel, sessions []int64) []string {
	plan := make([]string, len(sessions))
	var target string
	for i, ts := range sessions {
		if ts < start {
			continue
		}
		if (i-e.anchor)%n.Cadence == 0 && i > n.Lookback {
			best := one
			target = ""
			for _, symbol := range e.symbols {
				if symbol == "SPY" {
					continue
				}
				rows := e.rows[symbol]
				score := rows[i-1].close.Quo(rows[i-1-n.Lookback].close)
				if score.Cmp(best) > 0 {
					target, best = symbol, score
				}
			}
		}
		plan[i] = target
	}
	return plan
}

type plateauTier struct {
	Run
	Net   money.Decimal  `json:"net_return"`
	Trips int            `json:"breaker_trips"`
	Years []ManifestYear `json:"years"`
}

type plateauPoint struct {
	neighborhood
	Venues         map[string][3]plateauTier `json:"venues"`
	Passed         bool                      `json:"passed"`
	PassedAllTiers bool                      `json:"passed_all_tiers"`
}

type dispersion struct {
	Center         money.Decimal `json:"center_2x"`
	Min            money.Decimal `json:"neighbor_min_2x"`
	Max            money.Decimal `json:"neighbor_max_2x"`
	MedianAbsDelta money.Decimal `json:"median_absolute_delta_2x"`
}

// PlateauReport describes repeated historical observations. Passing rows
// never grant qualification, change the selected center or activate a route.
type PlateauReport struct {
	Status         string                `json:"status"`
	Route          string                `json:"route"`
	Tier3Locked    bool                  `json:"tier3_locked"`
	Split          string                `json:"split"`
	Synthetic      bool                  `json:"synthetic"`
	EnforceBreaker bool                  `json:"enforce_breaker"`
	Tapes          map[string]string     `json:"tape_sha256"`
	Center         neighborhood          `json:"center"`
	Grid           []plateauPoint        `json:"grid"`
	Neighbors      int                   `json:"neighbors"`
	Passed         int                   `json:"passed_neighbors"`
	Rate           money.Decimal         `json:"pass_rate"`
	RateAllTiers   money.Decimal         `json:"pass_rate_all_tiers"`
	Dispersion     map[string]dispersion `json:"net_dispersion"`
}

func (n neighborhood) tiers(e, c panel, plan []string) ([3]plateauTier, error) {
	var tiers [3]plateauTier
	p := pathPolicy{window: n.Window}
	for i := range tiers {
		marks, run, err := p.path(e, c, plan, nil, "invvol", EnforceBreaker, int64(i+1))
		if err != nil {
			return tiers, err
		}
		years, err := calendarYears(marks, run)
		if err != nil {
			return tiers, err
		}
		t := plateauTier{Run: run, Net: run.Final.Quo(money.Int(500)).Sub(one), Years: years}
		for _, year := range years {
			t.Trips += year.Trips
		}
		tiers[i] = t
	}
	return tiers, nil
}

func (point *plateauPoint) score() {
	point.Passed, point.PassedAllTiers = true, true
	for _, tiers := range point.Venues {
		var checks [3]QualificationRun
		for i, t := range tiers {
			checks[i] = QualificationRun{Net: t.Net, MaxDD: t.MaxDD, Hard: t.Hard, Peak: t.Peak, Halted: t.Halted, Dust: t.Dust}
		}
		point.PassedAllTiers = point.PassedAllTiers && strictGates(checks).Passed
		t := tiers[1]
		point.Passed = point.Passed && t.Net.Sign() > 0 && t.Trips == 0 && !t.Halted &&
			t.MaxDD.Cmp(money.MustParse("0.15")) < 0 && t.Dust == 0
	}
}

// Exclude the center from both rates and all neighbor statistics.
// The primary rate uses 2x on both venues. Keep all-tier risk separate.
func (r *PlateauReport) summarize() {
	var passedAllTiers int64
	var center plateauPoint
	for _, point := range r.Grid {
		if point.neighborhood == r.Center {
			center = point
			continue
		}
		r.Neighbors++
		if point.Passed {
			r.Passed++
		}
		if point.PassedAllTiers {
			passedAllTiers++
		}
	}
	count := money.Int(int64(r.Neighbors))
	r.Rate = money.Int(int64(r.Passed)).Quo(count)
	r.RateAllTiers = money.Int(passedAllTiers).Quo(count)
	r.Dispersion = make(map[string]dispersion)
	for venue, tiers := range center.Venues {
		d := dispersion{Center: tiers[1].Net}
		var distances []money.Decimal
		for _, point := range r.Grid {
			if point.neighborhood == r.Center {
				continue
			}
			v := point.Venues[venue][1].Net
			if len(distances) == 0 || v.Cmp(d.Min) < 0 {
				d.Min = v
			}
			if len(distances) == 0 || v.Cmp(d.Max) > 0 {
				d.Max = v
			}
			distances = append(distances, v.Sub(d.Center).Abs())
		}
		slices.SortFunc(distances, money.Decimal.Cmp)
		mid := len(distances) / 2
		d.MedianAbsDelta = distances[mid-1].Add(distances[mid]).Quo(money.Int(2))
		r.Dispersion[venue] = d
	}
}

// Plateau120d consumes only the three isolated Train+Val tapes. Pin real
// inputs to the independently verified Batch 30 bytes. All-synthetic mode
// uses the fixture calendar and is explicitly identified in the result.
func Plateau120d(etfPath, coinbasePath, alpacaPath string) (PlateauReport, error) {
	r := PlateauReport{Status: "NOT_QUALIFIED", Route: Route, Tier3Locked: true, Split: "trainval",
		EnforceBreaker: true, Center: neighborhood{120, 5, 20}, Tapes: make(map[string]string)}
	etf, hash, err := trainvalTape(etfPath, nil)
	if err != nil {
		return PlateauReport{}, err
	}
	r.Synthetic = etf.Source == "synthetic"
	if !r.Synthetic && (etf.Source != "macro" || hash != "f0bfc56917144df71de247f902582754adae4bb6f1319ea02b47e1e3e782f09d") {
		return PlateauReport{}, errInvalid
	}
	r.Tapes["etf"] = hash
	e, err := parse(etf, false)
	if err != nil {
		return PlateauReport{}, err
	}
	venues := make(map[string]panel)
	for _, input := range []struct{ venue, path, pin string }{
		{"coinbase", coinbasePath, "02ced1772c280b273319d47a7a3b31875b780aa85700ce12ec86cc95d231e01d"},
		{"alpaca", alpacaPath, "f8bc0ae4cc37b01e202524316a8ff89b203bd33b62890f8444506eef70112684"},
	} {
		tape, sum, err := trainvalTape(input.path, nil)
		if err != nil {
			return PlateauReport{}, err
		}
		if r.Synthetic && tape.Source != "synthetic" || !r.Synthetic && (tape.Source != input.venue || sum != input.pin) {
			return PlateauReport{}, errInvalid
		}
		c, err := parse(tape, true)
		if err != nil {
			return PlateauReport{}, err
		}
		c.volCap = true
		venues[input.venue], r.Tapes[input.venue] = c, sum
	}
	for _, lookback := range []int{90, 120, 150} {
		for _, cadence := range []int{3, 5, 10} {
			n := neighborhood{Lookback: lookback, Cadence: cadence}
			plan := n.plan(e, etf.Sessions)
			for _, window := range []int{15, 20, 30} {
				n.Window = window
				point := plateauPoint{neighborhood: n, Venues: make(map[string][3]plateauTier)}
				for venue, c := range venues {
					tiers, err := n.tiers(e, c, plan)
					if err != nil {
						return PlateauReport{}, err
					}
					point.Venues[venue] = tiers
				}
				point.score()
				r.Grid = append(r.Grid, point)
			}
		}
	}
	r.summarize()
	return r, nil
}
