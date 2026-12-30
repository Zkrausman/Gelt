//go:build legacy_batches

package barbell500

import "gelt/internal/money"

// ConjunctionPlateauReport measures sensitivity around one fixed manifest.
// The two pass rates and dispersion exclude the center. Worst drawdown
// covers every full path, including the center, at every fee tier.
type ConjunctionPlateauReport struct {
	Candidate      string                `json:"candidate"`
	Status         string                `json:"status"`
	Route          string                `json:"route"`
	Tier3Locked    bool                  `json:"tier3_locked"`
	Split          string                `json:"split"`
	Synthetic      bool                  `json:"synthetic"`
	EnforceBreaker bool                  `json:"enforce_breaker"`
	Tapes          map[string]string     `json:"tape_sha256"`
	Center         signedCenter          `json:"center"`
	Grid           []signedPoint         `json:"grid"`
	Neighbors      int                   `json:"neighbors"`
	Passed         int                   `json:"passed_neighbors"`
	Rate           money.Decimal         `json:"pass_rate"`
	RateAllTiers   money.Decimal         `json:"pass_rate_all_tiers"`
	Dispersion     map[string]dispersion `json:"net_dispersion"`
	WorstDD        money.Decimal         `json:"worst_max_dd"`
}

func (r *ConjunctionPlateauReport) summarize() {
	// Use exactly the Batch 32 neighbor denominator and median convention.
	s := SignedPlateauReport{Grid: r.Grid, Center: r.Center}
	s.summarize()
	r.Neighbors, r.Passed = s.Neighbors, s.Passed
	r.Rate, r.RateAllTiers, r.Dispersion = s.Rate, s.RateAllTiers, s.Dispersion
	for _, point := range r.Grid {
		for _, tiers := range point.Venues {
			for _, tier := range tiers {
				if tier.MaxDD.Cmp(r.WorstDD) > 0 {
					r.WorstDD = tier.MaxDD
				}
			}
		}
	}
}

// PlateauConjunction accepts either the three Batch 32 tapes in their
// original roles or an entirely synthetic fixture set. No grid parameter
// or fee tier can be selected by the caller.
func PlateauConjunction(etfPath, coinbasePath, alpacaPath string) (ConjunctionPlateauReport, error) {
	r := ConjunctionPlateauReport{
		Candidate: "barbell500-120d-signedvar-volcap-invvol",
		Status:    "NOT_QUALIFIED", Route: Route, Tier3Locked: true, Split: "trainval", EnforceBreaker: true,
		Center: signedCenter{28, neighborhood{120, 5, 20}}, Tapes: make(map[string]string),
	}
	var e panel
	var sessions []int64
	venues := make(map[string]panel)
	for _, input := range []struct{ key, source, path, pin string }{
		{"etf", "macro", etfPath, "f0bfc56917144df71de247f902582754adae4bb6f1319ea02b47e1e3e782f09d"},
		{"coinbase", "coinbase", coinbasePath, "02ced1772c280b273319d47a7a3b31875b780aa85700ce12ec86cc95d231e01d"},
		{"alpaca", "alpaca", alpacaPath, "f8bc0ae4cc37b01e202524316a8ff89b203bd33b62890f8444506eef70112684"},
	} {
		tape, hash, err := trainvalTape(input.path, nil)
		if err != nil {
			return ConjunctionPlateauReport{}, err
		}
		if input.key == "etf" {
			r.Synthetic = tape.Source == "synthetic"
		}
		if r.Synthetic && tape.Source != "synthetic" || !r.Synthetic && (tape.Source != input.source || hash != input.pin) {
			return ConjunctionPlateauReport{}, errInvalid
		}
		p, err := parse(tape, input.key != "etf")
		if err != nil {
			return ConjunctionPlateauReport{}, err
		}
		r.Tapes[input.key] = hash
		if input.key == "etf" {
			e, sessions = p, tape.Sessions
		} else {
			venues[input.key] = p
		}
	}
	for _, days := range []int{21, 28, 35} {
		gates := make(map[string][]bool)
		for venue, c := range venues {
			gates[venue] = signedWindowGate(c.rows["BTC/USD"], days)
		}
		for _, lookback := range []int{90, 120, 150} {
			n := neighborhood{Lookback: lookback, Cadence: 5}
			plan := n.plan(e, sessions)
			for _, window := range []int{15, 20, 30} {
				n.Window = window
				point := signedPoint{days, plateauPoint{neighborhood: n, Venues: make(map[string][3]plateauTier)}}
				for venue, c := range venues {
					tiers, err := conjunctionTiers(e, c, plan, gates[venue], window)
					if err != nil {
						return ConjunctionPlateauReport{}, err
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

// The selected breakout must be quiet at entry. The signed BTC gate
// governs entries and holds in both the account and its sizing control.
func conjunctionTiers(e, c panel, plan []string, gate []bool, window int) ([3]plateauTier, error) {
	c.volCap = true
	return (pathPolicy{window: window, gate: gate}).signedTiers(e, c, plan)
}
