package options

import (
	"time"

	"gelt/internal/money"
)

const (
	readinessThin = "INSUFFICIENT_OBSERVATIONS"
	readinessWide = "SPREAD_DRAG_PROHIBITIVE"
	readinessPass = "VIABLE_SHADOW_ONLY"
)

// ReadinessReport describes an indicative shadow screen. The equity lock
// is independent of the unconditional Tier 3 and qualification gates.
type ReadinessReport struct {
	Schema               string                    `json:"schema"`
	Tier3Locked          bool                      `json:"tier3_locked"`
	Route                string                    `json:"route"`
	Qualification        string                    `json:"qualification"`
	OptionsLiveUnlockUSD string                    `json:"options_live_unlock_usd"`
	OptionsLiveLocked    bool                      `json:"options_live_locked"`
	EquityUSD            string                    `json:"equity_usd"`
	Feed                 string                    `json:"feed"`
	Disclaimer           string                    `json:"disclaimer"`
	Terms                string                    `json:"contract_terms_status"`
	CollateralUSD        string                    `json:"max_collateral_usd"`
	CloseDTE             int                       `json:"close_dte"`
	FeeUSD               string                    `json:"fee_per_leg_usd"`
	LimitBPS             int                       `json:"drag_limit_bps"`
	Observations         []ComparisonObservation   `json:"observations"`
	Roots                map[string]*ReadinessRoot `json:"roots"`
}

type ReadinessRoot struct {
	Valid        int              `json:"valid_observations"`
	First        string           `json:"first_entry_date,omitempty"`
	Last         string           `json:"last_entry_date,omitempty"`
	SmallAccount string           `json:"small_account_verdict"`
	MinEquity    *string          `json:"min_equity_usd"`
	Verdict      string           `json:"verdict"`
	Widths       []ReadinessWidth `json:"widths"`
}

type ReadinessWidth struct {
	Width      string  `json:"width_usd"`
	Pairs      int     `json:"matched_pairs"`
	Missing    int     `json:"missing_exits"`
	Pending    int     `json:"pending"`
	MedianBPS  *string `json:"median_natural_drag_bps"`
	P90BPS     *string `json:"p90_natural_drag_bps"`
	MedianPct  *string `json:"median_natural_drag_pct_collateral"`
	P90Pct     *string `json:"p90_natural_drag_pct_collateral"`
	StressP90  *string `json:"p90_drag_bps_with_2x_fees"`
	PennyFloor string  `json:"penny_tick_2x_gross_bound_bps"`
	MinEquity  *string `json:"min_equity_usd"`
	Fits       bool    `json:"fits_15pct_cap"`
	Clears     bool    `json:"clears_both_fee_tiers"`
}

type readinessBucket struct {
	book            viabilityBook
	natural, stress []money.Decimal
	required        money.Decimal
}

func readinessMinimum(n money.Decimal) *string {
	// Never round the minimum down to an unfunded cent.
	cents, _ := money.Parse(n.Fixed(2))
	if cents.Cmp(n) < 0 {
		cents = cents.Add(money.MustParse("0.01"))
	}
	s := cents.Fixed(2)
	return &s
}

// EvaluateReadiness uses the same authenticated corpus, clock slots, terms,
// and fee tiers as EvaluateSmallAccountViability. Its adjacent-strike
// benchmark is separate from the observed fixed-width grid.
func EvaluateReadiness(terms ContractTerms, records []Snapshot, cfg ViabilityConfig, equity money.Decimal) (ReadinessReport, error) {
	frontier, err := EvaluateWidthFrontier(FrontierConfig{EquityUSD: equity, FeePerContractUSD: cfg.FeePerContractUSD})
	if err != nil {
		return ReadinessReport{}, err
	}
	v, err := EvaluateSmallAccountViability(terms, records, cfg)
	if err != nil {
		return ReadinessReport{}, err
	}
	cfg.MaxCollateralUSD = v.MaxCollateralUSD
	r := ReadinessReport{Schema: "gelt.options.readiness.v1", Tier3Locked: v.Tier3Locked, Route: v.Route, Qualification: v.Qualification,
		OptionsLiveUnlockUSD: frontier.OptionsLiveUnlockUSD, OptionsLiveLocked: frontier.GateStatus == viabilityLocked,
		EquityUSD: equity.Fixed(2), Feed: v.Feed, Disclaimer: v.Disclaimer, Terms: v.ContractTermsStatus,
		CollateralUSD: v.MaxCollateralUSD.Fixed(2), CloseDTE: v.CloseDTE, FeeUSD: cfg.FeePerContractUSD.String(),
		LimitBPS: verticalDragLimit, Observations: v.Observations, Roots: map[string]*ReadinessRoot{}}
	// Keep the theoretical two-penny combo separate from observed spreads.
	var penny FrontierScenario
	for _, s := range frontier.Scenarios {
		if s.Kind == "debit" && s.FeeMultiplier == 2 && s.ComboSpreadUSD == money.MustParse("0.02") {
			penny = s
			break
		}
	}
	buckets := map[string]map[money.Decimal]*readinessBucket{}
	for root, result := range v.Roots {
		r.Roots[root] = &ReadinessRoot{SmallAccount: result.SmallAccountVerdict, Verdict: readinessThin}
		buckets[root] = map[money.Decimal]*readinessBucket{}
		for _, width := range penny.Widths {
			buckets[root][width.WidthUSD] = &readinessBucket{}
		}
	}
	// Walk backward so each entry can find only the original OCCs at
	// their scheduled exit, including across gaps in the capture calendar.
	exits := map[time.Time]map[string]Quote{}
	last := records[len(records)-1].At.Truncate(time.Minute)
	for i := len(records) - 1; i >= 0; i-- {
		s := records[i]
		chain, err := auditChain(s)
		if err != nil {
			return ReadinessReport{}, err
		}
		slot := s.At.Truncate(time.Minute)
		day := slot.Truncate(24 * time.Hour)
		dueExpiry := day.AddDate(0, 0, cfg.CloseDTE)
		exits[slot] = map[string]Quote{}
		counted := map[string]bool{}
		strikes := make(map[money.Decimal]leg)
		for j, row := range chain {
			// Intermediate strikes need not be absent for a wider vertical.
			// Stay within a contiguous usable chain of one expiry and right.
			if j > 0 && (chain[j-1].Root != row.Root || chain[j-1].Right != row.Right || chain[j-1].Expiry != row.Expiry) {
				clear(strikes)
			}
			if !auditMarket(row) {
				clear(strikes)
				continue
			}
			if row.Expiry.Equal(dueExpiry) {
				exits[slot][row.OCC] = row.Quote
				continue
			}
			if !entryExpiry(row.Expiry, day) || !row.Expiry.After(dueExpiry) {
				continue
			}
			due := row.Expiry.AddDate(0, 0, -cfg.CloseDTE).Add(slot.Sub(day))
			for _, w := range penny.Widths {
				near, ok := strikes[row.Strike.Sub(w.WidthUSD)]
				if !ok {
					continue
				}
				wing := row.leg
				if row.Right == "P" {
					near, wing = wing, near
				}
				b := buckets[row.Root][w.WidthUSD]
				// Price every pair, but count the entry capture only once.
				if !b.match(near, wing, w.WidthUSD, exits[due], due.After(last), cfg, frontier, penny) || counted[row.Root] {
					continue
				}
				counted[row.Root] = true
				root := r.Roots[row.Root]
				root.Valid++
				root.First = day.Format(time.DateOnly)
				if root.Last == "" {
					root.Last = root.First
				}
			}
			strikes[row.Strike] = row.leg
		}
	}
	for name, root := range r.Roots {
		var min money.Decimal
		for _, w := range penny.Widths {
			b := buckets[name][w.WidthUSD]
			row := b.result(w, cfg.FeePerContractUSD, equity)
			root.Widths = append(root.Widths, row)
			if row.MinEquity != nil && (min.IsZero() || b.required.Cmp(min) < 0) {
				min = b.required
				root.MinEquity = row.MinEquity
			}
			if row.Pairs == 0 || row.Missing != 0 {
				continue
			}
			if root.Verdict == readinessThin {
				root.Verdict = readinessWide
			}
			if row.MinEquity != nil && row.Clears && row.Fits && root.SmallAccount == viabilityBench {
				root.Verdict = readinessPass
			}
		}
	}
	return r, nil
}

// A credit reserves the full strike width plus four positive fees, so no
// tested credit can fit the $100 ceiling. Use only matched, funded debits.
// The evaluator owns the eligibility, natural prices and realized drag.
func (b *readinessBucket) match(near, wing leg, width money.Decimal, exit map[string]Quote, pending bool, cfg ViabilityConfig, f FrontierReport, penny FrontierScenario) bool {
	prior := b.book.debit[1]
	b.book.observe(near, wing, exit, pending, cfg)
	now := &b.book.debit[1]
	if now.Pairs == prior.Pairs {
		return false
	}
	market := viabilityMarket(near.Quote, wing.Quote)
	// Each increment of pooled loss is entry mid plus full stressed drag.
	// Normalize the observed two-side spread to the frontier's per-share
	// average combo. Its debit premium percentage is USD per $1 of width.
	spread := now.loss.Sub(prior.loss).Sub(market.mid).Sub(penny.FeesUSD)
	combo := spread.Quo(money.Int(200))
	premium := market.ask.Quo(width)
	f.PremiumPct = &premium
	raw := f.scenario("debit", combo, 1, money.Decimal{})
	stress := f.scenario("debit", combo, 2, penny.FeePerContractUSD)
	for i, row := range stress.Widths {
		if row.WidthUSD == width {
			b.natural = append(b.natural, *raw.Widths[i].DragBPSOfMaxLoss)
			b.stress = append(b.stress, *row.DragBPSOfMaxLoss)
			if row.MinAccountUSDFor15PctCap.Cmp(b.required) > 0 {
				b.required = row.MinAccountUSDFor15PctCap
			}
			return true
		}
	}
	return false
}

func (b *readinessBucket) result(width FrontierWidth, fee, equity money.Decimal) ReadinessWidth {
	tier := b.book.result(fee).FeeStress
	s := tier[1].Debit
	row := ReadinessWidth{Width: width.WidthUSD.Fixed(2), Pairs: s.Pairs, Missing: s.MissingExits, Pending: s.Pending,
		PennyFloor: width.DragBPSFloor.Fixed(18), Clears: tier[0].Debit.clears() && s.clears()}
	if s.Pairs == 0 {
		return row
	}
	var natural, stress CorpusStats
	natural.percentiles(b.natural)
	stress.percentiles(b.stress)
	display := func(d money.Decimal) *string { v := d.Fixed(18); return &v }
	row.MedianBPS, row.P90BPS = display(*natural.MedianSpreadBPS), display(*natural.P90SpreadBPS)
	row.MedianPct = display(natural.MedianSpreadBPS.Quo(money.Int(100)))
	row.P90Pct = display(natural.P90SpreadBPS.Quo(money.Int(100)))
	row.StressP90 = display(*stress.P90SpreadBPS)
	row.Fits = equity.Cmp(b.required) >= 0
	if s.MissingExits == 0 && stress.P90SpreadBPS.Cmp(money.Int(verticalDragLimit)) <= 0 {
		row.MinEquity = readinessMinimum(b.required)
	}
	return row
}
