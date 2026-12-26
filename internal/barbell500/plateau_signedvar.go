package barbell500

import (
	"slices"
	"time"

	"gelt/internal/money"
)

type signedCenter struct {
	SignedWindow int `json:"signed_window"`
	neighborhood
}

type signedPoint struct {
	SignedWindow int `json:"signed_window"`
	plateauPoint
}

// SignedPlateauReport keeps the 28/120/20 hypothesis fixed. The two rates
// and all dispersion statistics exclude that point.
type SignedPlateauReport struct {
	Status         string                            `json:"status"`
	Route          string                            `json:"route"`
	Tier3Locked    bool                              `json:"tier3_locked"`
	Split          string                            `json:"split"`
	Synthetic      bool                              `json:"synthetic"`
	EnforceBreaker bool                              `json:"enforce_breaker"`
	Tapes          map[string]string                 `json:"tape_sha256"`
	Center         signedCenter                      `json:"center"`
	Grid           []signedPoint                     `json:"grid"`
	Neighbors      int                               `json:"neighbors"`
	Passed         int                               `json:"passed_neighbors"`
	Rate           money.Decimal                     `json:"pass_rate"`
	RateAllTiers   money.Decimal                     `json:"pass_rate_all_tiers"`
	Dispersion     map[string]dispersion             `json:"net_dispersion"`
	Partial2023    map[string]map[string]signedTrace `json:"partial_2023_120d_fixed_25bp_2x"`
}

func (r *SignedPlateauReport) summarize() {
	var center signedPoint
	var neighbors []signedPoint
	var all int64
	for _, p := range r.Grid {
		if (signedCenter{p.SignedWindow, p.neighborhood}) == r.Center {
			center = p
			continue
		}
		neighbors = append(neighbors, p)
		if p.Passed {
			r.Passed++
		}
		if p.PassedAllTiers {
			all++
		}
	}
	r.Neighbors = len(neighbors)
	n := money.Int(int64(r.Neighbors))
	r.Rate = money.Int(int64(r.Passed)).Quo(n)
	r.RateAllTiers = money.Int(all).Quo(n)
	r.Dispersion = make(map[string]dispersion)
	for venue, tiers := range center.Venues {
		d := dispersion{Center: tiers[1].Net}
		var distances, nets []money.Decimal
		for _, p := range neighbors {
			net := p.Venues[venue][1].Net
			nets = append(nets, net)
			distances = append(distances, net.Sub(d.Center).Abs())
		}
		d.Min, d.Max = slices.MinFunc(nets, money.Decimal.Cmp), slices.MaxFunc(nets, money.Decimal.Cmp)
		slices.SortFunc(distances, money.Decimal.Cmp)
		mid := len(distances) / 2
		d.MedianAbsDelta = distances[mid-1].Add(distances[mid]).Quo(money.Int(2))
		r.Dispersion[venue] = d
	}
}

// Fixed-cap crypto P&L isolates the filter from allocation transfers.
// Keep the year-end open mark, including any position still held.
type signedTrace struct {
	Eligible int           `json:"eligible_opens"`
	Allowed  int           `json:"permitted_opens"`
	Vetoes   []string      `json:"blocked_quiet_breakouts"`
	Events   []signedEvent `json:"events"`
	Closing  money.Decimal `json:"crypto_closing_usd"`
	Fees     money.Decimal `json:"crypto_fees_usd"`
	Account  ManifestYear  `json:"account"`
}

type signedEvent struct {
	Date   string        `json:"date"`
	Symbol string        `json:"symbol"`
	Reason string        `json:"reason"`
	Mark   money.Decimal `json:"crypto_mark_usd"`
}

func (t *signedTrace) observe(ts int64, i int, old string, b *sleeve, gate []bool, flat bool) {
	at := time.Unix(ts, 0).UTC()
	if at.Year() != 2023 {
		return
	}
	t.Closing, t.Fees = b.mark, b.fees
	allowed := gate == nil || gate[i]
	if !flat && i >= 56 {
		t.Eligible++
		if allowed {
			t.Allowed++
		} else if old == "" {
			quietOnly := b.panel
			quietOnly.volCap = true
			if s := quietOnly.choose(i, ""); s != "" {
				t.Vetoes = append(t.Vetoes, at.Format(time.DateOnly)+" "+s)
			}
		}
	}
	if old == b.held {
		return
	}
	event := signedEvent{at.Format(time.DateOnly), b.held, "entry", b.mark}
	if old != "" {
		event.Symbol, event.Reason = old, "breakout_exit"
		if flat {
			event.Reason = "breaker_exit"
		} else if !allowed && b.choose(i, old) == old {
			event.Reason = "gate_exit"
		}
	}
	t.Events = append(t.Events, event)
}

func signedDiagnostics(e, c panel, plan []string, gate []bool) (map[string]signedTrace, error) {
	traces := make(map[string]signedTrace)
	for _, variant := range []string{"volcap_55_20", "signedvar_55_20", "signedvar_volcap_55_20"} {
		c.volCap = variant != "signedvar_55_20"
		t := signedTrace{Events: []signedEvent{}, Vetoes: []string{}}
		p := pathPolicy{window: 20, trace: &t}
		if variant != "volcap_55_20" {
			p.gate = gate
		}
		marks, run, err := p.path(e, c, plan, nil, "fixed_25bp", EnforceBreaker, 2)
		if err != nil {
			return nil, err
		}
		years, err := calendarYears(marks, run)
		if err != nil {
			return nil, err
		}
		t.Account = years[0]
		traces[variant] = t
	}
	return traces, nil
}

func (p pathPolicy) signedTiers(e, c panel, plan []string) ([3]plateauTier, error) {
	var tiers [3]plateauTier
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
		for _, y := range years {
			t.Trips += y.Trips
		}
		tiers[i] = t
	}
	return tiers, nil
}

// PlateauSignedVar accepts only the pinned, physically separate Train+Val
// tapes or three synthetic fixtures. Both venues share the ETF plan.
func PlateauSignedVar(etfPath, coinbasePath, alpacaPath string) (SignedPlateauReport, error) {
	r := SignedPlateauReport{Status: "NOT_QUALIFIED", Route: Route, Tier3Locked: true, Split: "trainval", EnforceBreaker: true,
		Center: signedCenter{28, neighborhood{120, 5, 20}}, Tapes: make(map[string]string), Partial2023: make(map[string]map[string]signedTrace)}
	venues := make(map[string]panel)
	var e panel
	var sessions []int64
	for _, input := range []struct{ key, source, path, pin string }{
		{"etf", "macro", etfPath, "f0bfc56917144df71de247f902582754adae4bb6f1319ea02b47e1e3e782f09d"},
		{"coinbase", "coinbase", coinbasePath, "02ced1772c280b273319d47a7a3b31875b780aa85700ce12ec86cc95d231e01d"},
		{"alpaca", "alpaca", alpacaPath, "f8bc0ae4cc37b01e202524316a8ff89b203bd33b62890f8444506eef70112684"},
	} {
		tape, hash, err := trainvalTape(input.path, nil)
		if err != nil {
			return SignedPlateauReport{}, err
		}
		if input.key == "etf" {
			r.Synthetic = tape.Source == "synthetic"
		}
		if r.Synthetic && tape.Source != "synthetic" || !r.Synthetic && (tape.Source != input.source || hash != input.pin) {
			return SignedPlateauReport{}, errInvalid
		}
		panel, err := parse(tape, input.key != "etf")
		if err != nil {
			return SignedPlateauReport{}, err
		}
		r.Tapes[input.key] = hash
		if input.key == "etf" {
			e, sessions = panel, tape.Sessions
		} else {
			venues[input.key] = panel
		}
	}
	for _, days := range []int{21, 28, 35} {
		gates := make(map[string][]bool)
		for venue, c := range venues {
			gates[venue] = signedWindowGate(c.rows["BTC/USD"], days)
			if days == r.Center.SignedWindow {
				diag, err := signedDiagnostics(e, c, plan120d(e, sessions), gates[venue])
				if err != nil {
					return SignedPlateauReport{}, err
				}
				r.Partial2023[venue] = diag
			}
		}
		for _, lookback := range []int{90, 120, 150} {
			n := neighborhood{Lookback: lookback, Cadence: 5}
			plan := n.plan(e, sessions)
			for _, window := range []int{15, 20, 30} {
				n.Window = window
				pt := signedPoint{days, plateauPoint{neighborhood: n, Venues: make(map[string][3]plateauTier)}}
				for venue, c := range venues {
					p := pathPolicy{window: window, gate: gates[venue]}
					tiers, err := p.signedTiers(e, c, plan)
					if err != nil {
						return SignedPlateauReport{}, err
					}
					pt.Venues[venue] = tiers
				}
				pt.score()
				r.Grid = append(r.Grid, pt)
			}
		}
	}
	r.summarize()
	return r, nil
}
