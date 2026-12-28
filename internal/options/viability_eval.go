package options

import (
	"slices"
	"time"

	"gelt/internal/money"
)

const (
	viabilityLocked = "LOCKED_BELOW_2500_USD"
	viabilityBench  = "SHADOW_BENCH_ELIGIBLE"
)

// ViabilityConfig prices one vertical at a time. Zero collateral selects
// the $75 research budget. Fees are per leg, per contract, per side.
type ViabilityConfig struct {
	MaxCollateralUSD  money.Decimal
	CloseDTE          int
	FeePerContractUSD money.Decimal
}

type ViabilityReport struct {
	Tier3Locked          bool                      `json:"tier3_locked"`
	Route                string                    `json:"route"`
	Qualification        string                    `json:"qualification"`
	OptionsLiveUnlockUSD string                    `json:"options_live_unlock_usd"`
	Feed                 string                    `json:"feed"`
	Disclaimer           string                    `json:"disclaimer"`
	ContractTermsStatus  string                    `json:"contract_terms_status"`
	MaxCollateralUSD     money.Decimal             `json:"max_collateral_usd"`
	CloseDTE             int                       `json:"close_dte"`
	Observations         []ComparisonObservation   `json:"observations"`
	Roots                map[string]*RootViability `json:"roots"`
}

type RootViability struct {
	SmallAccountVerdict string           `json:"small_account_verdict"`
	FeeStress           [2]ViabilityTier `json:"fee_stress"`
}

type ViabilityTier struct {
	Multiplier int            `json:"fee_multiplier"`
	Fee        money.Decimal  `json:"fee_per_leg_contract"`
	Debit      ViabilityStats `json:"debit"`
	Credit     ViabilityStats `json:"credit"`
}

// Nil metrics mean there is no matched observation. Missing exits are
// reported independently of entries whose close date has yet to arrive.
type ViabilityStats struct {
	Status                 string         `json:"status"`
	Pairs                  int            `json:"pairs"`
	MissingExits           int            `json:"missing_exits"`
	Pending                int            `json:"pending"`
	BreakevenWinRatePct    *money.Decimal `json:"breakeven_win_rate_pct"`
	MedianDragPctMaxProfit *money.Decimal `json:"median_drag_pct_max_profit"`
	MeanNetChangeUSD       *money.Decimal `json:"mean_net_change_usd"`
}

type viabilitySample struct {
	ViabilityStats
	dragPct          []money.Decimal
	loss, width, net money.Decimal
}

type viabilityBook struct {
	debit, credit [2]viabilitySample
}

// EvaluateSmallAccountViability measures quote changes under a full-width
// stress. No fills, portfolio allocation or contract terms are inferred.
func EvaluateSmallAccountViability(terms ContractTerms, records []Snapshot, cfg ViabilityConfig) (ViabilityReport, error) {
	if cfg.MaxCollateralUSD.IsZero() {
		cfg.MaxCollateralUSD = money.Int(75)
	}
	switch cfg.MaxCollateralUSD {
	case money.Int(50), money.Int(75), money.Int(100):
	default:
		return ViabilityReport{}, errFixture
	}
	if cfg.CloseDTE < 5 || cfg.CloseDTE > 14 || !cfg.FeePerContractUSD.Valid() ||
		cfg.FeePerContractUSD.Sign() <= 0 || !snapshotPrice.MatchString(cfg.FeePerContractUSD.String()) {
		return ViabilityReport{}, errFixture
	}
	audit, err := terms.AuditCorpus(records, cfg.CloseDTE)
	if err != nil || audit.ContractTermsStatus != "VERIFIED_STANDARD_CONTRACTS" {
		return ViabilityReport{}, errFixture
	}
	r := ViabilityReport{
		Tier3Locked: audit.Tier3Locked, Route: audit.Route, Qualification: audit.Qualification,
		OptionsLiveUnlockUSD: audit.OptionsLiveUnlockUSD, Feed: audit.Feed, Disclaimer: audit.Disclaimer,
		ContractTermsStatus: audit.ContractTermsStatus, MaxCollateralUSD: cfg.MaxCollateralUSD,
		CloseDTE: cfg.CloseDTE, Roots: make(map[string]*RootViability),
	}
	books := map[string]*viabilityBook{"SPY": {}, "QQQ": {}, "IBIT": {}}
	var lastSlot time.Time
	for _, record := range records {
		at := record.At
		slot := at.Truncate(time.Minute)
		scheduled := at.Hour() == 15 && at.Minute() == 0 || at.Hour() == 19 && at.Minute() == 45
		if !scheduled || at.Weekday() == time.Saturday || at.Weekday() == time.Sunday || slot.Equal(lastSlot) {
			return ViabilityReport{}, errFixture
		}
		lastSlot = slot
		r.Observations = append(r.Observations, ComparisonObservation{record.Name, at})
	}

	// Index only due quotes. The original adjacent entry strikes are fixed
	// before looking up either exit leg. Never bridge a rejected entry row.
	exits := make(map[time.Time]map[string]Quote)
	for i := len(records) - 1; i >= 0; i-- {
		record := records[i]
		chain, err := auditChain(record)
		if err != nil {
			return ViabilityReport{}, err
		}
		slot := record.At.Truncate(time.Minute)
		day := slot.Truncate(24 * time.Hour)
		dueExpiry := day.AddDate(0, 0, cfg.CloseDTE)
		exits[slot] = make(map[string]Quote)
		for j, row := range chain {
			if !auditMarket(row) {
				continue
			}
			if row.Expiry.Equal(dueExpiry) {
				exits[slot][row.OCC] = row.Quote
				continue
			}
			if j == 0 || !entryExpiry(row.Expiry, day) || !row.Expiry.After(dueExpiry) {
				continue
			}
			near, wing := chain[j-1], row
			if !auditMarket(near) || near.Root != wing.Root || near.Right != wing.Right || near.Expiry != wing.Expiry {
				continue
			}
			if row.Right == "P" {
				near, wing = wing, near
			}
			due := row.Expiry.AddDate(0, 0, -cfg.CloseDTE).Add(slot.Sub(day))
			books[row.Root].observe(near.leg, wing.leg, exits[due], due.After(lastSlot), cfg)
		}
	}
	for root, book := range books {
		r.Roots[root] = book.result(cfg.FeePerContractUSD)
	}
	return r, nil
}

// Bid and ask are the two natural values of the debit vertical in USD.
// Their difference is exactly the sum of both observed leg widths.
type verticalMarket struct {
	bid, ask, mid money.Decimal
}

func viabilityMarket(near, wing Quote) verticalMarket {
	bid := near.Bid.Sub(wing.Ask).Mul(money.Int(100))
	ask := near.Ask.Sub(wing.Bid).Mul(money.Int(100))
	return verticalMarket{bid, ask, bid.Add(ask).Quo(money.Int(2))}
}

func (b *viabilityBook) observe(near, wing leg, exits map[string]Quote, pending bool, cfg ViabilityConfig) {
	width := near.Strike.Sub(wing.Strike).Abs().Mul(money.Int(100))
	entry := viabilityMarket(near.Quote, wing.Quote)
	if entry.mid.Sign() <= 0 || entry.mid.Cmp(width) >= 0 {
		return
	}
	debit := entry.ask.Cmp(width) < 0
	credit := entry.bid.Sign() > 0
	x, xOK := exits[near.OCC]
	y, yOK := exits[wing.OCC]
	var exit verticalMarket
	var spread, change money.Decimal
	usable := xOK && yOK
	if usable {
		exit = viabilityMarket(x, y)
		usable = exit.mid.Sign() >= 0 && exit.mid.Cmp(width) <= 0
		spread = entry.ask.Sub(entry.bid).Add(exit.ask.Sub(exit.bid))
		change = exit.mid.Sub(entry.mid)
	}
	for i := range b.debit {
		fees := cfg.FeePerContractUSD.Mul(money.Int(4 * int64(i+1)))
		drag := spread.Add(fees)
		if debit && entry.ask.Add(fees).Cmp(cfg.MaxCollateralUSD) <= 0 {
			b.debit[i].add(pending, usable && exit.bid.Sign() >= 0, width, entry.mid, drag, change)
		}
		// Never finance gross width with the opening credit.
		if credit && width.Add(fees).Cmp(cfg.MaxCollateralUSD) <= 0 {
			b.credit[i].add(pending, usable && exit.ask.Cmp(width) <= 0, width, width.Sub(entry.mid), drag, money.Int(0).Sub(change))
		}
	}
}

func (s *viabilitySample) add(pending, usable bool, width, loss, drag, change money.Decimal) {
	if pending {
		s.Pending++
		return
	}
	if !usable {
		s.MissingExits++
		return
	}
	s.Pairs++
	s.width = s.width.Add(width)
	s.loss = s.loss.Add(loss).Add(drag)
	s.net = s.net.Add(change).Sub(drag)
	s.dragPct = append(s.dragPct, drag.Mul(money.Int(100)).Quo(width.Sub(loss)))
}

func (s *viabilitySample) finish() ViabilityStats {
	s.Status = "UNAVAILABLE"
	if s.Pairs == 0 {
		return s.ViabilityStats
	}
	if s.MissingExits == 0 {
		s.Status = "AVAILABLE"
	} else {
		s.Status = "INCOMPLETE"
	}
	// Common binary win probability that offsets the pooled stressed
	// loss. Keep values above 100% visible when costs exhaust profit.
	rate := s.loss.Mul(money.Int(100)).Quo(s.width)
	mean := s.net.Quo(money.Int(int64(s.Pairs)))
	slices.SortFunc(s.dragPct, money.Decimal.Cmp)
	median := s.dragPct[s.Pairs/2]
	if s.Pairs%2 == 0 {
		median = median.Add(s.dragPct[s.Pairs/2-1]).Quo(money.Int(2))
	}
	s.BreakevenWinRatePct, s.MedianDragPctMaxProfit, s.MeanNetChangeUSD = &rate, &median, &mean
	return s.ViabilityStats
}

func (s ViabilityStats) clears() bool {
	return s.Status == "AVAILABLE" && s.MeanNetChangeUSD.Sign() > 0 &&
		s.BreakevenWinRatePct.Cmp(money.Int(100)) < 0 && s.MedianDragPctMaxProfit.Cmp(money.Int(100)) < 0
}

func (b *viabilityBook) result(fee money.Decimal) *RootViability {
	r := &RootViability{SmallAccountVerdict: viabilityLocked}
	for i := range r.FeeStress {
		r.FeeStress[i] = ViabilityTier{
			Multiplier: i + 1, Fee: fee.Mul(money.Int(int64(i + 1))),
			Debit: b.debit[i].finish(), Credit: b.credit[i].finish(),
		}
	}
	a, z := r.FeeStress[0], r.FeeStress[1]
	if a.Debit.clears() && z.Debit.clears() || a.Credit.clears() && z.Credit.clears() {
		r.SmallAccountVerdict = viabilityBench
	}
	return r
}
