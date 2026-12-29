package options

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"time"

	"gelt/internal/etfshadow"
	"gelt/internal/money"
)

// LiquidityReport compares independent day-one cohorts on the same indicative tape.
type LiquidityReport struct {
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
	Grid        [9]LiquidityCell         `json:"grid"`
}

// LiquidityObservation attributes each position's cumulative P&L to the
// observed DTE. No change is attributed to theta in isolation.
type LiquidityObservation struct {
	At         time.Time      `json:"at"`
	Root       string         `json:"root"`
	DTE        int            `json:"dte"`
	State      string         `json:"state"`
	Realized   money.Decimal  `json:"realized_pnl_usd"`
	Unrealized *money.Decimal `json:"unrealized_pnl_usd"`
}

type LiquidityCell struct {
	StressLocks
	Cap            money.Decimal          `json:"spread_cap_pct"`
	MinDTE         int                    `json:"entry_dte_min"`
	MaxDTE         int                    `json:"entry_dte_max"`
	Candidates     int                    `json:"candidate_pairs"`
	Passed         int                    `json:"passing_pairs"`
	FilterSurvival *money.Decimal         `json:"filter_survival"`
	Trades         int                    `json:"trade_count"`
	SkippedBudget  int                    `json:"skipped_budget_count"`
	Due            int                    `json:"scheduled_close_count"`
	Closed         int                    `json:"closed_count"`
	ExitSurvival   *money.Decimal         `json:"exit_survival"`
	Open           int                    `json:"open_count"`
	Unresolved     int                    `json:"unresolved_quote_holds"`
	Drag           money.Decimal          `json:"natural_spread_drag_usd"`
	Realized       money.Decimal          `json:"realized_pnl_usd"`
	Unrealized     *money.Decimal         `json:"unrealized_pnl_usd"`
	Fees           money.Decimal          `json:"fees_usd"`
	Cash           money.Decimal          `json:"cash_usd"`
	Equity         *money.Decimal         `json:"equity_usd"`
	OpenRisk       money.Decimal          `json:"open_risk_usd"`
	ExitReserve    money.Decimal          `json:"exit_reserve_usd"`
	Observations   []LiquidityObservation `json:"observations"`
	Rolls          []StressRoll           `json:"rolls"`
}

type liquidityRun struct {
	cell *LiquidityCell
	best map[string]*forwardSpread
	stressRun
}

// ReplayLiquidityCalibration applies the full two-leg width cap only at
// entry. Never censor a wide exit, substitute a contract, or reuse cell cash.
func (terms ContractTerms) ReplayLiquidityCalibration(records []Snapshot, spots map[string]money.Decimal, cash, fee money.Decimal, closeDTE int) (LiquidityReport, error) {
	days, err := latestLedgerSessions(records)
	if err != nil || len(days) < 2 || !ConsecutiveSnapshotSessions(days) || len(spots) == 0 || len(spots) > 3 ||
		!cash.Valid() || cash.Sign() <= 0 || !fee.Valid() || fee.Sign() < 0 || closeDTE < 2 || closeDTE >= 45 {
		return LiquidityReport{}, errFixture
	}
	for root, spot := range spots {
		if (root != "SPY" && root != "QQQ" && root != "IBIT") || !spot.Valid() || spot.Sign() <= 0 {
			return LiquidityReport{}, errFixture
		}
	}
	limit := money.Int(250)
	if cash.Cmp(limit) < 0 {
		limit = cash
	}
	// A valid fee can exhaust the budget. Screen first and let fund count the skip.
	if !fee.Mul(money.Int(4)).Valid() {
		return LiquidityReport{}, errFixture
	}
	// Check the whole series, even superseded clocks, unused roots and
	// observations after the final close. OCC shape never attests deliverables.
	hash := sha256.New()
	for _, s := range records {
		var record chainRecord
		if len(s.Data) > 8<<20 || json.Unmarshal(s.Data, &record) != nil {
			return LiquidityReport{}, errFixture
		}
		for _, q := range record.Quotes {
			if !terms.standard[q.Symbol] {
				return LiquidityReport{}, errFixture
			}
		}
		if _, err := fmt.Fprintf(hash, "%s=%s\n", s.Name, s.At.Format(time.RFC3339Nano)); err != nil {
			return LiquidityReport{}, errFixture
		}
	}
	legs, err := decodeSnapshot(days[0])
	if err != nil {
		return LiquidityReport{}, err
	}
	report := LiquidityReport{
		StressLocks: StressLocks{"NOT_QUALIFIED", "ROUTE_SHADOW_ONLY", true, "2500.00", "0.00"},
		Feed:        "indicative", InputSHA256: fmt.Sprintf("%x", hash.Sum(nil)), FirstAt: days[0].At,
		LastAt: days[len(days)-1].At, Sessions: len(days), CloseDTE: closeDTE, Cash: cash, Fee: fee, Spots: maps.Clone(spots),
	}
	var runs [9]liquidityRun
	for i, capPct := range [...]int64{5, 10, 15} {
		for j, band := range [...][2]int{{14, 21}, {22, 30}, {31, 45}} {
			k := 3*i + j
			cell := &report.Grid[k]
			*cell = LiquidityCell{StressLocks: report.StressLocks, Cap: money.Int(capPct), MinDTE: band[0], MaxDTE: band[1]}
			runs[k] = liquidityRun{cell: cell, best: make(map[string]*forwardSpread),
				stressRun: stressRun{tier: &StressTier{}, rolls: make(map[string]*StressRoll),
					ledger: ForwardLedger{InitialCash: cash, Cash: cash, Fee: fee, CloseDTE: closeDTE}}}
		}
	}
	if err := report.screen(legs, runs[:]); err != nil {
		return LiquidityReport{}, err
	}
	entry := make(map[string]leg, len(legs))
	for _, l := range legs {
		entry[l.OCC] = l
	}
	var cohort []*forwardSpread
	roots := slices.Sorted(maps.Keys(spots))
	for i := range runs {
		runs[i].fund(roots, limit, report.FirstAt, entry)
		runs[i].record(report.FirstAt)
		cohort = append(cohort, runs[i].active...)
	}
	for _, s := range days[1:] {
		chain, bad, err := forwardChain(s, cohort)
		if err != nil {
			return LiquidityReport{}, err
		}
		quotes := make(map[string]leg, len(chain))
		for _, l := range chain {
			quotes[l.OCC] = l
		}
		for i := range runs {
			runs[i].observe(s.At, quotes, quotes, bad)
			runs[i].record(s.At)
		}
	}
	for i := range runs {
		if !runs[i].summarize() {
			return LiquidityReport{}, errFixture
		}
	}
	return report, nil
}

// Test adjacency in the original chain. Filtering individual legs first
// could accidentally create a new pair across a rejected strike.
func (r *LiquidityReport) screen(legs []leg, runs []liquidityRun) error {
	sessions, err := etfshadow.Sessions(time.Date(2027, 12, 31, 23, 59, 59, 0, time.UTC))
	if err != nil {
		return errFixture
	}
	for i := 1; i < len(legs); i++ {
		long, short := legs[i-1], legs[i]
		if long.Right == "P" {
			long, short = short, long
		}
		spot, ok := r.Spots[long.Root]
		if !ok || !entryExpiry(long.Expiry, r.FirstAt) {
			continue
		}
		width, err := long.width(short.Contract, spot)
		price := long.Ask.Sub(short.Bid)
		if err != nil || price.Sign() <= 0 || price.Cmp(width) >= 0 {
			continue
		}
		target := long.Expiry.AddDate(0, 0, -r.CloseDTE)
		next, _ := slices.BinarySearchFunc(sessions, target.AddDate(0, 0, 1), time.Time.Compare)
		if next == 0 || target.After(sessions[len(sessions)-1].Truncate(24*time.Hour)) {
			continue
		}
		deadline := sessions[next-1].Truncate(24 * time.Hour)
		if !deadline.After(r.FirstAt) {
			continue
		}
		dte := int(long.Expiry.Sub(r.FirstAt.Truncate(24*time.Hour)) / (24 * time.Hour))
		spread := long.Ask.Sub(long.Bid).Add(short.Ask.Sub(short.Bid)).Mul(money.Int(100))
		debit := price.Mul(money.Int(100))
		for j := range runs {
			run := &runs[j]
			cell := run.cell
			if dte < cell.MinDTE || dte > cell.MaxDTE {
				continue
			}
			cell.Candidates++
			if spread.Cmp(price.Mul(cell.Cap)) > 0 {
				continue
			}
			cell.Passed++
			if prior := run.best[long.Root]; prior != nil && prior.position.Book.Debit.Cmp(debit) <= 0 {
				continue
			}
			fees := r.Fee.Mul(money.Int(2))
			book := Book{Long: long.OCC, Short: short.OCC, Remaining: 1, Debit: debit, Basis: debit,
				MaxLoss: debit, Cash: fees, Fees: fees, Realized: money.Int(0).Sub(fees)}
			if run.ledger.markOrClose(&book, long, short, false) != "" {
				return errFixture
			}
			run.best[long.Root] = &forwardSpread{expiry: long.Expiry, deadline: deadline,
				position: PortfolioPosition{Root: long.Root, Allocated: debit.Add(fees).Add(fees), Book: book}}
		}
	}
	return nil
}

func (r *liquidityRun) fund(roots []string, left money.Decimal, at time.Time, quotes map[string]leg) {
	r.tier.Rolls = make([]StressRoll, 0, len(roots))
	for _, root := range roots {
		p := r.best[root]
		if p == nil {
			continue
		}
		if p.position.Allocated.Cmp(left) > 0 {
			r.cell.SkippedBudget++
			continue
		}
		left = left.Sub(p.position.Allocated)
		r.ledger.Cash = r.ledger.Cash.Sub(p.position.Allocated)
		e := r.ledger.event(p, quotes, nil, at, true)
		r.ledger.Drag = r.ledger.Drag.Add(e.Drag)
		r.active = append(r.active, p)
		r.tier.Rolls = append(r.tier.Rolls, StressRoll{Root: root, Long: e.Long, Short: e.Short, EntryAsk: e.LongPrice, EntryBid: e.ShortPrice,
			State: "OPEN", Scheduled: p.deadline.Format(time.DateOnly)})
		r.rolls[root] = &r.tier.Rolls[len(r.tier.Rolls)-1]
	}
}

func (r *liquidityRun) record(at time.Time) {
	for _, p := range r.active {
		roll := r.rolls[p.position.Root]
		if roll.ClosedAt != nil && roll.ClosedAt.Before(at) || roll.HeldAt != nil && roll.HeldAt.Before(at) {
			continue
		}
		b := p.position.Book
		obs := LiquidityObservation{At: at, Root: roll.Root, State: roll.State, Realized: b.Realized,
			DTE: int(p.expiry.Sub(at.Truncate(24*time.Hour)) / (24 * time.Hour))}
		if p.hold == "" {
			obs.Unrealized = &b.Unrealized
		}
		r.cell.Observations = append(r.cell.Observations, obs)
	}
}

func survivalRatio(passed, total int) *money.Decimal {
	if total == 0 {
		return nil
	}
	ratio := money.Int(int64(passed)).Quo(money.Int(int64(total)))
	return &ratio
}

func (r *liquidityRun) summarize() bool {
	if !r.finish() {
		return false
	}
	c, t := r.cell, r.tier
	c.FilterSurvival = survivalRatio(c.Passed, c.Candidates)
	c.Trades, c.Due, c.Closed, c.Open, c.Unresolved = len(r.active), t.Due, t.Closed, t.Open, t.Unresolved
	c.ExitSurvival = survivalRatio(c.Closed, c.Due)
	c.Drag, c.Realized, c.Unrealized, c.Fees = t.Drag, t.Realized, t.Unrealized, t.Fees
	c.Cash, c.Equity, c.OpenRisk, c.ExitReserve, c.Rolls = t.Cash, t.Equity, t.OpenRisk, t.ExitReserve, t.Rolls
	return c.Closed <= c.Due && c.Trades == c.Open+c.Closed
}
