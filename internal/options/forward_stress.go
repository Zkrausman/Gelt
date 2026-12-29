package options

import (
	"maps"
	"slices"
	"time"

	"gelt/internal/money"
)

// StressReport compares the same funded day-one contracts under three
// independent execution assumptions. No tier may choose alternative legs.
type StressReport struct {
	StressLocks
	Feed        string                   `json:"feed"`
	InputSHA256 string                   `json:"input_sha256"`
	FirstAt     time.Time                `json:"first_at"`
	LastAt      time.Time                `json:"last_at"`
	Sessions    int                      `json:"session_count"`
	CloseDTE    int                      `json:"close_dte"`
	Cash        money.Decimal            `json:"initial_cash_usd"`
	Fee         money.Decimal            `json:"fee_per_leg_contract"`
	Spots       map[string]money.Decimal `json:"spots"`
	Skipped     []string                 `json:"ledger_skipped_roots,omitempty"`
	LedgerHolds int                      `json:"ledger_unresolved_quote_holds"`
	Tiers       [3]StressTier            `json:"tiers"`
}

type StressLocks struct {
	Status               string `json:"status"`
	Route                string `json:"route"`
	Tier3Locked          bool   `json:"tier3_locked"`
	OptionsLiveUnlockUSD string `json:"options_live_unlock_usd"`
	LiveAllocated        string `json:"live_allocated"`
}

type StressTier struct {
	StressLocks
	Multiplier    money.Decimal  `json:"spread_multiplier"`
	Realized      money.Decimal  `json:"realized_pnl_usd"`
	Unrealized    *money.Decimal `json:"unrealized_pnl_usd"`
	Drag          money.Decimal  `json:"natural_spread_drag_usd"`
	Fees          money.Decimal  `json:"fees_usd"`
	Cash          money.Decimal  `json:"cash_usd"`
	OpenRisk      money.Decimal  `json:"open_risk_usd"`
	ExitReserve   money.Decimal  `json:"exit_reserve_usd"`
	Equity        *money.Decimal `json:"equity_usd"`
	Open          int            `json:"open_count"`
	Closed        int            `json:"closed_count"`
	Flattened     int            `json:"flattened_dte2_count"`
	SkippedWide   int            `json:"skipped_wide_count"`
	SkippedBudget int            `json:"skipped_budget_count"`
	Due           int            `json:"scheduled_close_count"`
	GapSessions   int            `json:"missing_quote_sessions"`
	Unresolved    int            `json:"unresolved_quote_holds"`
	Rolls         []StressRoll   `json:"rolls"`
}

// A scheduled session is never evidence of a closing trade. Prices, close
// time and actual DTE stay null unless both legs were executable together.
type StressRoll struct {
	Root        string         `json:"root"`
	Long        string         `json:"long"`
	Short       string         `json:"short"`
	State       string         `json:"state"`
	Reason      string         `json:"reason,omitempty"`
	Scheduled   string         `json:"scheduled_close_date,omitempty"`
	EntryAsk    *money.Decimal `json:"entry_long_ask"`
	EntryBid    *money.Decimal `json:"entry_short_bid"`
	GapSessions int            `json:"missing_quote_sessions"`
	HeldAt      *time.Time     `json:"held_at"`
	ClosedAt    *time.Time     `json:"closed_at"`
	CloseDTE    *int           `json:"executed_close_dte"`
	ExitBid     *money.Decimal `json:"exit_long_bid"`
	ExitAsk     *money.Decimal `json:"exit_short_ask"`
}

type stressRun struct {
	tier   *StressTier
	ledger ForwardLedger
	active []*forwardSpread
	rolls  map[string]*StressRoll
}

// ReplayForwardStress validates the unmodified observations first. In
// particular, an entry veto must not conceal bad provenance later in the tape.
func ReplayForwardStress(records []Snapshot, spots map[string]money.Decimal, cash, fee money.Decimal, closeDTE int) (StressReport, error) {
	days, err := latestLedgerSessions(records)
	if err != nil {
		return StressReport{}, err
	}
	base, err := ReplayForwardLedger(days, spots, cash, fee, closeDTE)
	if err != nil {
		return StressReport{}, err
	}
	locks := StressLocks{base.Status, base.Route, base.Tier3Locked, base.OptionsLiveUnlockUSD, base.LiveAllocated}
	report := StressReport{
		StressLocks: locks, Feed: base.Feed, InputSHA256: base.InputSHA256,
		FirstAt: days[0].At, LastAt: days[len(days)-1].At, Sessions: len(days),
		CloseDTE: closeDTE, Cash: cash, Fee: fee, Spots: maps.Clone(spots),
		Skipped: base.Skipped, LedgerHolds: base.Unresolved,
	}
	legs, err := decodeSnapshot(days[0])
	if err != nil {
		return StressReport{}, err
	}
	entries, err := base.forwardEntries(legs, spots, days[0].At)
	if err != nil {
		return StressReport{}, err
	}
	// Keep the original positions immutable even if every tier skips a
	// root. The ledger already authenticated all post-close observations.
	var cohort []*forwardSpread
	for _, e := range base.Sessions[0].Events {
		cohort = append(cohort, entries[e.Root])
	}
	var runs [3]stressRun
	for i, multiplier := range [...]money.Decimal{money.Int(1), money.MustParse("1.5"), money.Int(2)} {
		tier := &report.Tiers[i]
		*tier = StressTier{StressLocks: locks, Multiplier: multiplier, Rolls: make([]StressRoll, len(cohort))}
		runs[i] = stressRun{tier: tier, rolls: make(map[string]*StressRoll),
			ledger: ForwardLedger{InitialCash: cash, Cash: cash, Fee: fee, CloseDTE: closeDTE}}
		runs[i].enter(cohort, stressQuotes(legs, cohort, multiplier), days[0].At)
	}
	for _, day := range days[1:] {
		chain, bad, err := forwardChain(day, cohort)
		if err != nil {
			return StressReport{}, err
		}
		natural := stressQuotes(chain, cohort, money.Int(1))
		for i := range runs {
			run := &runs[i]
			run.observe(day.At, natural, stressQuotes(chain, cohort, run.tier.Multiplier), bad)
		}
	}
	for i := range runs {
		if !runs[i].finish() {
			return StressReport{}, errFixture
		}
	}
	return report, nil
}

// Widen both sides outward by half the additional width. Never round to
// a tick, clamp a nonpositive bid, or substitute a midpoint for a fill.
func stressQuotes(legs []leg, cohort []*forwardSpread, multiplier money.Decimal) map[string]leg {
	quotes := make(map[string]leg)
	factor := multiplier.Sub(money.Int(1)).Quo(money.Int(2))
	for _, l := range legs {
		for _, p := range cohort {
			b := p.position.Book
			if l.OCC != b.Long && l.OCC != b.Short {
				continue
			}
			offset := l.Ask.Sub(l.Bid).Mul(factor)
			l.Bid, l.Ask = l.Bid.Sub(offset), l.Ask.Add(offset)
			quotes[l.OCC] = l
			break
		}
	}
	return quotes
}

func (r *stressRun) enter(cohort []*forwardSpread, quotes map[string]leg, at time.Time) {
	left := money.Int(250)
	if r.ledger.Cash.Cmp(left) < 0 {
		left = r.ledger.Cash
	}
	limits := DefaultSpreadLimits()
	for i, original := range cohort {
		p := *original
		b := &p.position.Book
		roll := &r.tier.Rolls[i]
		*roll = StressRoll{Root: p.position.Root, Long: b.Long, Short: b.Short}
		long, short := quotes[b.Long], quotes[b.Short]
		price := long.Ask.Sub(short.Bid)
		// Entry filters never veto exits. Quote ages were checked against
		// the original observation in decodeSnapshot before widening.
		reason := limits.quality(long.Quote, at, at)
		if reason == "" {
			reason = limits.quality(short.Quote, at, at)
		}
		if reason == "" && price.Cmp(long.Strike.Sub(short.Strike).Abs()) >= 0 {
			reason = "debit_at_or_above_width"
		}
		if reason != "" {
			roll.State, roll.Reason = "SKIPPED_WIDE", reason
			r.tier.SkippedWide++
			continue
		}
		debit := price.Mul(money.Int(100))
		p.position.Allocated = debit.Add(r.ledger.Fee.Mul(money.Int(4)))
		if p.position.Allocated.Cmp(left) > 0 {
			roll.State = "SKIPPED_BUDGET"
			r.tier.SkippedBudget++
			continue
		}
		left = left.Sub(p.position.Allocated)
		r.ledger.Cash = r.ledger.Cash.Sub(p.position.Allocated)
		b.Basis, b.MaxLoss, b.Debit = debit, debit, debit
		// Widening only reduces the signed liquidation mark of an
		// already validated vertical.
		b.Unrealized = long.Bid.Sub(short.Ask).Mul(money.Int(100)).Sub(debit)
		e := r.ledger.event(&p, quotes, nil, at, true)
		r.ledger.Drag = r.ledger.Drag.Add(e.Drag)
		roll.Scheduled = p.deadline.Format(time.DateOnly)
		roll.State, roll.EntryAsk, roll.EntryBid = "OPEN", e.LongPrice, e.ShortPrice
		r.active = append(r.active, &p)
		r.rolls[roll.Root] = roll
	}
}

func (r *stressRun) observe(at time.Time, raw, quotes map[string]leg, bad map[string]string) {
	// Credit exits settle before any closing debits, as in the ledger.
	order := slices.Clone(r.active)
	priority := func(p *forwardSpread) int {
		b := p.position.Book
		if !at.Before(p.deadline) && quotes[b.Long].Bid.Cmp(quotes[b.Short].Ask) < 0 {
			return 1
		}
		return 0
	}
	slices.SortStableFunc(order, func(a, b *forwardSpread) int { return priority(a) - priority(b) })
	gap := false
	for _, p := range order {
		b := p.position.Book
		if b.Remaining == 0 || at.Truncate(24*time.Hour).After(p.deadline) {
			continue
		}
		roll := r.rolls[p.position.Root]
		if !at.Before(p.deadline) {
			r.tier.Due++
		}
		if bad[b.Long] == "missing" || bad[b.Short] == "missing" {
			roll.GapSessions++
			gap = true
		}
		if p.hold != "" {
			continue
		}
		if bad[b.Long] == "" && bad[b.Short] == "" {
			long, short := raw[b.Long], raw[b.Short]
			switch {
			case long.Bid.Sub(short.Ask).Cmp(long.Strike.Sub(short.Strike).Abs()) > 0:
				p.hold = "invalid_vertical"
			case !quotes[b.Long].valid() || !quotes[b.Short].valid():
				p.hold = "nonpositive_widened_bid"
			}
		}
		if p.hold == "" {
			e := r.ledger.event(p, quotes, bad, at, false)
			if e.Action == "CLOSE" {
				roll.State, roll.ClosedAt, roll.CloseDTE = "CLOSED", &at, &e.DTE
				roll.ExitBid, roll.ExitAsk = e.LongPrice, e.ShortPrice
				r.ledger.Drag = r.ledger.Drag.Add(e.Drag)
				if e.DTE == 2 {
					r.tier.Flattened++
				}
			}
		}
		if p.hold != "" {
			roll.State, roll.HeldAt, roll.Reason = "UNRESOLVED_HOLD", &at, p.hold
		}
	}
	if gap {
		r.tier.GapSessions++
	}
}

func (r *stressRun) finish() bool {
	l, tier := &r.ledger, r.tier
	if !l.reconcile(r.active) {
		return false
	}
	tier.Cash, tier.Equity, tier.Fees, tier.Drag = l.Cash, l.Equity, l.Fees, l.Drag
	tier.OpenRisk, tier.ExitReserve = l.OpenRisk, l.ExitReserve
	tier.Realized, tier.Unrealized = l.Realized, l.Unrealized
	tier.Open, tier.Closed, tier.Unresolved = l.Open, l.Closed, l.Unresolved
	return true
}
